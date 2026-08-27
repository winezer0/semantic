package lspclient

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/winezer0/semantic/internal/logging"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// NotificationHandler defines a handler for server notifications.
type NotificationHandler func(method string, params json.RawMessage)

// RequestHandler defines a handler for server reverse requests.
type RequestHandler func(method string, params json.RawMessage) (result any, err *JSONRPCError)

// Client represents a JSON-RPC over LSP client instance.
type Client struct {
	transport   Transport
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	reqID       atomic.Int64
	pending     sync.Map
	logger      *slog.Logger
	done        chan struct{}
	mu          sync.Mutex
	shutting    bool       // Client is shutting down.
	closed      bool       // Client is closed.
	writeMu     sync.Mutex // Serializes stdin frame writes, independent of mu to avoid deadlocks.
	notifMu     sync.RWMutex
	notifMap    map[string]NotificationHandler
	reqMu       sync.RWMutex
	reqMap      map[string]RequestHandler
	CallTimeout time.Duration // Timeout per Call; 0 means no timeout (default 30s).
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
		return nil, err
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
		transport:   t,
		stdin:       stdin,
		stdout:      stdout,
		logger:      logging.Normalize(logger),
		done:        make(chan struct{}),
		notifMap:    make(map[string]NotificationHandler),
		reqMap:      make(map[string]RequestHandler),
		CallTimeout: 3 * time.Second,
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
	id := c.reqID.Add(1)
	respCh := make(chan *jsonRPCResponse, 1)
	c.pending.Store(id, respCh)
	defer c.pending.Delete(id)
	if err := c.send(jsonRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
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
	case <-time.After(c.CallTimeout):
		// Drain the pending channel to prevent goroutine leak if response arrives later
		go func() { respCh <- nil }()
		return fmt.Errorf("LSP call %q timed out after %v", method, c.CallTimeout)
	}
}

// Notify sends a notification without waiting for a response.
func (c *Client) Notify(method string, params any) error {
	return c.send(jsonRPCNotification{JSONRPC: "2.0", Method: method, Params: params})
}

// Shutdown closes the client and releases transport resources.
func (c *Client) Shutdown() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		if c.transport != nil {
			_ = c.transport.Stop()
		}
		return nil
	}
	if c.shutting {
		c.mu.Unlock()
		return nil
	}
	c.shutting = true
	sendsShutdown := c.transport != nil && c.transport.SendsShutdown()
	c.mu.Unlock()
	if sendsShutdown {
		// 1. Send shutdown request and wait for response.
		// Note: We use Call here, which blocks waiting for the server's response.
		// If the server crashes while handling shutdown, Call may return an error, but we still proceed to send exit.
		err := c.Call("shutdown", nil, nil)
		if err != nil {
			c.logger.Warn("LSP shutdown request failed", slog.Any("error", err))
		}
		// 2. Send exit notification.
		_ = c.Notify("exit", nil)
		// 3. Give the process a short buffer time to clean up and exit on its own.
		// Many LSP servers (e.g. pyright) need some time to release resources after receiving exit.
		time.Sleep(100 * time.Millisecond)
	}
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.done)
		// Close stdin to unblock any send goroutine that may be blocked on Write.
		_ = c.stdin.Close()
	}
	c.mu.Unlock()
	if c.transport == nil {
		return nil
	}
	return c.transport.Stop()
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
		// Attempt to restart reading after a short backoff so transient panics don't kill the client permanently
		time.Sleep(100 * time.Millisecond)
		go c.readResponses()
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
