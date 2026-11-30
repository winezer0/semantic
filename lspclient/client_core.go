package lspclient

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/winezer0/semantic/internal/logging"
)

const (
	shutdownDeadlineMessage        = "LSP shutdown handshake deadline exceeded"
	lifecyclePanicMessage          = "LSP lifecycle operation panicked: %v"
	invalidTransportStreamsMessage = "LSP transport returned incomplete stdio streams"
)

// NotificationHandler defines a handler for server notifications.
type NotificationHandler func(method string, params json.RawMessage)

// RequestHandler defines a handler for server reverse requests.
type RequestHandler func(method string, params json.RawMessage) (result any, err *JSONRPCError)

// Client represents a JSON-RPC over LSP client instance.
type Client struct {
	abortOnce    sync.Once
	abortErr     error
	shutdownOnce sync.Once
	shutdownDone chan struct{}
	shutdownErr  error
	transport    Transport
	stdin        io.WriteCloser
	stdout       *bufio.Reader
	reqID        atomic.Int64
	pending      sync.Map
	logger       *slog.Logger
	done         chan struct{}
	mu           sync.Mutex
	shutting     bool       // Client is shutting down.
	closed       bool       // Client is closed.
	writeMu      sync.Mutex // Serializes stdin frame writes, independent of mu to avoid deadlocks.
	notifMu      sync.RWMutex
	notifMap     map[string]NotificationHandler
	reqMu        sync.RWMutex
	reqMap       map[string]RequestHandler
	CallTimeout  time.Duration // Timeout per Call; new clients default to 10s.
}
type jsonRPCRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}
type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}
type jsonRPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}
type JSONRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Error returns a standard JSON-RPC error description.
func (e *JSONRPCError) Error() string {
	return fmt.Sprintf("LSP error %d: %s", e.Code, e.Message)
}

// NewClient creates an LSP client via subprocess.
func NewClient(command string, args, env []string, workspaceRoot string, logger *slog.Logger) (*Client, error) {
	return NewClientWithTransport(&SpawnTransport{Command: command, Args: args, Env: env, WorkspaceRoot: workspaceRoot}, logger)
}

// NewClientWithTransport creates a client instance with the specified transport layer.
func NewClientWithTransport(t Transport, logger *slog.Logger) (*Client, error) {
	stdin, stdout, err := t.Start()
	if err != nil {
		return nil, errors.Join(err, lifecycleOperation(t.Stop))
	}
	if stdin == nil || stdout == nil {
		return nil, errors.Join(errors.New(invalidTransportStreamsMessage), lifecycleOperation(t.Stop))
	}
	if logger == nil {
		logger = logging.Nop()
	}
	return newClient(t, stdin, bufio.NewReader(stdout), logger), nil
}

// NewClientFromPipes creates a client instance from given stdin writer and stdout reader, used for testing.
func NewClientFromPipes(stdin io.WriteCloser, stdout *bufio.Reader, logger *slog.Logger) *Client {
	return newClient(nil, stdin, stdout, logger)
}

// newClient is the common constructor for creating and starting a Client.
func newClient(t Transport, stdin io.WriteCloser, stdout *bufio.Reader, logger *slog.Logger) *Client {
	if logger == nil {
		logger = logging.Nop()
	}
	c := &Client{
		transport:    t,
		stdin:        stdin,
		stdout:       stdout,
		logger:       logging.Normalize(logger),
		done:         make(chan struct{}),
		shutdownDone: make(chan struct{}),
		notifMap:     make(map[string]NotificationHandler),
		reqMap:       make(map[string]RequestHandler),
		CallTimeout:  10 * time.Second,
	}
	go c.readResponses()
	return c
}

// OnNotification registers a notification handler for the specified method.
func (c *Client) OnNotification(method string, handler NotificationHandler) {
	c.notifMu.Lock()
	defer c.notifMu.Unlock()
	c.notifMap[method] = handler
}

// OnRequest registers a reverse request handler for the specified method.
func (c *Client) OnRequest(method string, handler RequestHandler) {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()
	c.reqMap[method] = handler
}

// Done returns the client lifecycle completion channel.
func (c *Client) Done() <-chan struct{} { return c.done }

// Call sends a request and waits for the response.
func (c *Client) Call(method string, params any, result any) error {
	return c.call(method, params, result, c.CallTimeout)
}

// call applies one operation's deadline without mutating shared client configuration.
func (c *Client) call(method string, params any, result any, timeout time.Duration) error {
	id := c.reqID.Add(1)
	respCh := make(chan *jsonRPCResponse, 1)
	c.pending.Store(id, respCh)
	defer c.pending.Delete(id)
	if err := c.send(jsonRPCRequest{JSONRPC: JSONRPCVersion, ID: id, Method: method, Params: params}); err != nil {
		return fmt.Errorf("send %s: %w", method, err)
	}
	select {
	case resp := <-respCh:
		if resp.Error != nil {
			return resp.Error
		}
		if result != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, result)
		}
		return nil
	case <-c.done:
		return fmt.Errorf("LSP server exited")
	case <-time.After(timeout):
		// Deferred deletion makes late responses harmless without a drain goroutine.
		return fmt.Errorf("LSP call %q timed out after %v", method, timeout)
	}
}

// Notify sends a notification without waiting for a response.
func (c *Client) Notify(method string, params any) error {
	return c.send(jsonRPCNotification{JSONRPC: JSONRPCVersion, Method: method, Params: params})
}

const shutdownGrace = 3 * time.Second

// Shutdown completes the LSP handshake within a bounded grace period and joins cleanup.
func (c *Client) Shutdown() error {
	c.shutdownOnce.Do(func() {
		defer close(c.shutdownDone)
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if !closed && c.transport != nil && c.transport.SendsShutdown() {
			handshake := make(chan error, 1)
			go func() {
				handshake <- lifecycleOperation(func() error {
					err := c.call(MethodShutdown, nil, nil, shutdownGrace)
					return errors.Join(err, c.Notify(MethodExit, nil))
				})
			}()
			select {
			case c.shutdownErr = <-handshake:
			case <-time.After(shutdownGrace):
				c.shutdownErr = errors.New(shutdownDeadlineMessage)
			}
		}
		c.shutdownErr = errors.Join(c.shutdownErr, c.Abort())
	})
	<-c.shutdownDone
	return c.shutdownErr
}

// Abort interrupts protocol I/O and waits for owned transport cleanup.
func (c *Client) Abort() error {
	c.abortOnce.Do(func() {
		c.mu.Lock()
		if !c.closed {
			c.closed = true
			close(c.done)
		}
		c.mu.Unlock()
		c.abortErr = lifecycleOperation(c.stdin.Close)
		if errors.Is(c.abortErr, os.ErrClosed) {
			c.abortErr = nil
		}
		if c.transport != nil {
			c.abortErr = errors.Join(c.abortErr, lifecycleOperation(c.transport.Stop))
		}
	})
	return c.abortErr
}

// lifecycleOperation preserves cleanup errors even when an injected transport panics.
func lifecycleOperation(operation func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf(lifecyclePanicMessage, value)
		}
	}()
	return operation()
}

// send sends a message in LSP Content-Length frame format.
// Uses an independent writeMu lock to serialize frame writes, not sharing the mu lock with closed checks,
// to avoid tcp/pipe write blocking from stalling other goroutines' closed checks.
func (c *Client) send(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	// Quick connection state check.
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("client is closed")
	}
	c.mu.Unlock()
	// Frame write serialization (independent lock, not blocked inside the closed lock).
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := io.WriteString(c.stdin, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))); err != nil {
		return err
	}
	_, err = c.stdin.Write(data)
	return err
}

// readResponses continuously reads and dispatches server messages.
func (c *Client) readResponses() {
	defer func() {
		if r := recover(); r != nil {
			c.logger.Warn("readResponses recovered from panic", slog.Any("recover", r))
		}
		select {
		case <-c.done:
			return
		default:
		}
		c.mu.Lock()
		if !c.closed {
			c.closed = true
			close(c.done)
		}
		c.mu.Unlock()

	}()
	for {
		contentLength := -1
		for {
			line, err := c.stdout.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if strings.HasPrefix(line, "Content-Length:") {
				value := strings.TrimSpace(strings.TrimPrefix(line, "Content-Length:"))
				n, err := strconv.Atoi(value)
				if err != nil {
					c.logger.Warn("invalid Content-Length header, skipping message",
						slog.String("value", value), slog.Any("error", err))
					contentLength = -1
					break
				}
				contentLength = n
			}
		}
		if contentLength < 0 {
			continue
		}
		body := make([]byte, contentLength)
		if _, err := io.ReadFull(c.stdout, body); err != nil {
			return
		}
		c.dispatch(body)
	}
}

// SimulateServerExit simulates an unexpected language server exit, used for testing reconnection scenarios.
// Marks the client as closed and cancels all pending requests.
func (c *Client) SimulateServerExit() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.done)
	}
	c.mu.Unlock()
}
