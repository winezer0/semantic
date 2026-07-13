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

// Transport 定义客户端与语言服务之间的底层传输抽象。
type Transport interface {
	Start() (io.WriteCloser, io.Reader, error)
	Stop() error
	SendsShutdown() bool
	Description() string
}

// SpawnTransport 表示通过子进程 stdio 建立的语言服务传输。
type SpawnTransport struct {
	Command       string
	Args          []string
	Env           []string
	WorkspaceRoot string
	cmd           *exec.Cmd
}

// Start 启动语言服务进程并返回其标准输入输出管道。
// stderr 不绑定到 os.Stderr，避免子进程日志污染主进程输出；
// 同时防止 Windows 上 stderr 管道未消费导致缓冲区满而阻塞进程。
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

// Stop 停止语言服务子进程并等待资源释放。
// Windows 上使用 taskkill /F /T 杀进程树，避免孙进程（Java/PHP 等）
// 持有管道导致 cmd.Wait() 永不返回。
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
		// 先尝试优雅 kill，Windows 上额外杀进程树
		if runtime.GOOS == "windows" && pid > 0 {
			_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
		} else {
			_ = s.cmd.Process.Kill()
		}
		// 最多再等 3 秒，还不返回就放弃（管道被孙进程持有时会永远阻塞）
		select {
		case err := <-done:
			return err
		case <-time.After(3 * time.Second):
			return fmt.Errorf("process %d did not exit after kill", pid)
		}
	}
}

// SendsShutdown 返回当前传输是否需要发送标准 LSP 关闭握手。
func (s *SpawnTransport) SendsShutdown() bool { return true }

// Description 返回当前传输的可读描述。
func (s *SpawnTransport) Description() string { return s.Command }

// DialTransport 表示连接到外部托管语言服务的网络传输。
type DialTransport struct {
	Network    string
	Address    string
	conn       net.Conn
	connWriter *dialWriter
}

// Start 建立到外部语言服务的连接并返回读写句柄。
func (d *DialTransport) Start() (io.WriteCloser, io.Reader, error) {
	conn, err := net.Dial(d.Network, d.Address)
	if err != nil {
		return nil, nil, fmt.Errorf("dial %s %s: %w", d.Network, d.Address, err)
	}
	d.conn = conn
	d.connWriter = &dialWriter{conn: conn}
	return d.connWriter, conn, nil
}

// Stop 关闭底层网络连接。
func (d *DialTransport) Stop() error {
	if d.conn == nil {
		return nil
	}
	return d.conn.Close()
}

// SendsShutdown 返回拨号模式下是否需要主动关闭服务端。
func (d *DialTransport) SendsShutdown() bool { return false }

// Description 返回当前网络传输的可读描述。
func (d *DialTransport) Description() string { return d.Network + " " + d.Address }

// Write 将数据写入底层网络连接。
func (w *dialWriter) Write(p []byte) (int, error) { return w.conn.Write(p) }

// Close 保持底层连接不被误关闭。
func (w *dialWriter) Close() error { return nil }

type dialWriter struct{ conn net.Conn }
