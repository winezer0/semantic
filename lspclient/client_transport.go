package lspclient

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// Transport defines the underlying transport abstraction between the client and the language server.
type Transport interface {
	Start() (io.WriteCloser, io.Reader, error)
	Stop() error
	SendsShutdown() bool
	Description() string
}

// SpawnTransport represents a language server transport established via subprocess stdio.
type SpawnTransport struct {
	Command       string
	Args          []string
	Env           []string
	WorkspaceRoot string
	cmd           *exec.Cmd
}

// Start starts the language server process and returns its stdin/stdout pipes.
// stderr is not bound to os.Stderr to avoid child process logs polluting the main process output;
// it also prevents stderr pipe buffer from filling up and blocking the process on Windows.
func (s *SpawnTransport) Start() (io.WriteCloser, io.Reader, error) {
	cmd := exec.Command(s.Command, s.Args...)
	cmd.Dir = s.WorkspaceRoot
	cmd.Stderr = io.Discard
	if len(s.Env) > 0 {
		cmd.Env = append(os.Environ(), s.Env...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start %s: %w", s.Command, err)
	}
	s.cmd = cmd
	return stdin, stdout, nil
}

// Stop stops the language server subprocess and waits for resource release.
// Uses taskkill /F /T on Windows to kill the process tree, preventing child processes (Java/PHP etc.)
// from holding pipes and causing cmd.Wait() to never return.
func (s *SpawnTransport) Stop() error {
	if s.cmd == nil || s.cmd.Process == nil {
		return nil
	}
	pid := s.cmd.Process.Pid
	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		// Try graceful kill first; on Windows additionally kill the process tree.
		if runtime.GOOS == "windows" && pid > 0 {
			_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
		} else {
			_ = s.cmd.Process.Kill()
		}
		// Wait at most 3 more seconds, give up if not returned (pipes held by child processes may block forever).
		select {
		case err := <-done:
			return err
		case <-time.After(3 * time.Second):
			return fmt.Errorf("process %d did not exit after kill", pid)
		}
	}
}

// SendsShutdown returns whether this transport needs to send a standard LSP shutdown handshake.
func (s *SpawnTransport) SendsShutdown() bool { return true }

// Description returns a human-readable description of this transport.
func (s *SpawnTransport) Description() string { return s.Command }

// DialTransport represents a network transport connecting to an externally hosted language server.
type DialTransport struct {
	Network    string
	Address    string
	conn       net.Conn
	connWriter *dialWriter
}

// Start establishes a connection to the external language server and returns read/write handles.
func (d *DialTransport) Start() (io.WriteCloser, io.Reader, error) {
	conn, err := net.Dial(d.Network, d.Address)
	if err != nil {
		return nil, nil, fmt.Errorf("dial %s %s: %w", d.Network, d.Address, err)
	}
	d.conn = conn
	d.connWriter = &dialWriter{conn: conn}
	return d.connWriter, conn, nil
}

// Stop closes the underlying network connection.
func (d *DialTransport) Stop() error {
	if d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

// SendsShutdown returns whether dial mode needs to proactively shut down the server.
func (d *DialTransport) SendsShutdown() bool { return false }

// Description returns a human-readable description of this network transport.
func (d *DialTransport) Description() string { return d.Network + " " + d.Address }

// Write writes data to the underlying network connection.
func (w *dialWriter) Write(p []byte) (int, error) { return w.conn.Write(p) }

// Close prevents the underlying connection from being accidentally closed.
func (w *dialWriter) Close() error { return nil }

type dialWriter struct{ conn net.Conn }
