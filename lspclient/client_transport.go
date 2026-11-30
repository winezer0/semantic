package lspclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/winezer0/processkit/processrunner"
)

const (
	transportExitGrace             = 250 * time.Millisecond
	transportCleanupTimeout        = 15 * time.Second
	transportAlreadyStartedMessage = "transport already started"
	transportStoppedMessage        = "transport has been stopped"
	transportDialFailureMessage    = "dial %s %s: %w"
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
	mu            sync.Mutex
	handle        *processrunner.Handle
	stopped       bool
}

// Start starts the language server process and returns its stdin/stdout pipes.
// stderr is not bound to os.Stderr to avoid child process logs polluting the main process output;
// it also prevents stderr pipe buffer from filling up and blocking the process on Windows.
func (s *SpawnTransport) Start() (io.WriteCloser, io.Reader, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, nil, errors.New(transportStoppedMessage)
	}
	if s.handle != nil {
		return nil, nil, errors.New(transportAlreadyStartedMessage)
	}
	env, err := processrunner.ParseEnvironment(s.Env)
	if err != nil {
		return nil, nil, err
	}
	handle, streams, err := processrunner.StartStdio(context.Background(), processrunner.Invocation{
		Name: s.Command, Binary: s.Command, Args: s.Args, Directory: s.WorkspaceRoot, Environment: env,
	})
	if err != nil {
		return nil, nil, err
	}
	s.handle = handle
	return streams.Stdin, streams.Stdout, nil
}

// Stop stops the language server subprocess and waits for resource release.
// A bounded grace period precedes tree cancellation; cleanup errors remain observable.
func (s *SpawnTransport) Stop() error {
	s.mu.Lock()
	s.stopped = true
	handle := s.handle
	s.mu.Unlock()
	if handle == nil {
		return nil
	}
	select {
	case <-handle.Done():
	case <-time.After(transportExitGrace):
		handle.Stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), transportCleanupTimeout)
	defer cancel()
	result, err := handle.Wait(ctx)
	if result.StopReason == processrunner.StopCanceled && errors.Is(err, context.Canceled) {
		// Cancellation is requested by this owner; independent cleanup failures survive.
		return handle.CleanupError()
	}
	return err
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
	mu         sync.Mutex
	stopped    bool
	stopErr    error
}

// Start establishes a connection to the external language server and returns read/write handles.
func (d *DialTransport) Start() (io.WriteCloser, io.Reader, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return nil, nil, errors.New(transportStoppedMessage)
	}
	if d.conn != nil {
		return nil, nil, errors.New(transportAlreadyStartedMessage)
	}
	conn, err := net.DialTimeout(d.Network, d.Address, 10*time.Second)
	if err != nil {
		return nil, nil, fmt.Errorf(transportDialFailureMessage, d.Network, d.Address, err)
	}
	d.conn = conn
	d.connWriter = &dialWriter{conn: conn}
	return d.connWriter, conn, nil
}

// Stop closes the underlying network connection.
func (d *DialTransport) Stop() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.stopped {
		d.stopped = true
		if d.conn != nil {
			d.stopErr = d.conn.Close()
		}
	}
	return d.stopErr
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
