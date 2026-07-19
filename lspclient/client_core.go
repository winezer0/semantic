package lspclient

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/zap"
)

// NotificationHandler 定义服务端通知的处理函数。
type NotificationHandler func(method string, params json.RawMessage)

// RequestHandler 定义服务端反向请求的处理函数。
type RequestHandler func(method string, params json.RawMessage) (result any, err *JSONRPCError)

// Client 表示一个 JSON-RPC over LSP 的客户端实例。
type Client struct {
	transport   Transport
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	reqID       atomic.Int64
	pending     sync.Map
	logger      *zap.Logger
	done        chan struct{}
	mu          sync.Mutex
	shutting    bool       //客户端关闭中
	closed      bool       //客户端已关闭
	writeMu     sync.Mutex // 保护 stdin 帧写入的串行化，独立于 mu 避免死锁
	notifMu     sync.RWMutex
	notifMap    map[string]NotificationHandler
	reqMu       sync.RWMutex
	reqMap      map[string]RequestHandler
	CallTimeout time.Duration // 每次 Call 的超时时间，0 表示不超时（默认 30s）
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

// Error 返回标准 JSON-RPC 错误描述。
func (e *JSONRPCError) Error() string {
	return fmt.Sprintf("LSP error %d: %s", e.Code, e.Message)
}

// NewClient 基于子进程方式创建 LSP 客户端。
func NewClient(command string, args, env []string, workspaceRoot string, logger *zap.Logger) (*Client, error) {
	return NewClientWithTransport(&SpawnTransport{Command: command, Args: args, Env: env, WorkspaceRoot: workspaceRoot}, logger)
}

// NewClientWithTransport 基于指定传输层创建客户端实例。
func NewClientWithTransport(t Transport, logger *zap.Logger) (*Client, error) {
	stdin, stdout, err := t.Start()
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return newClient(t, stdin, bufio.NewReader(stdout), logger), nil
}

// NewClientFromPipes 基于给定的 stdin writer 和 stdout reader 创建客户端实例，用于测试。
func NewClientFromPipes(stdin io.WriteCloser, stdout *bufio.Reader, logger *zap.Logger) *Client {
	return newClient(nil, stdin, stdout, logger)
}

// newClient 创建并启动 Client 的通用构造函数。
func newClient(t Transport, stdin io.WriteCloser, stdout *bufio.Reader, logger *zap.Logger) *Client {
	if logger == nil {
		logger = zap.NewNop()
	}
	c := &Client{
		transport:   t,
		stdin:       stdin,
		stdout:      stdout,
		logger:      logger,
		done:        make(chan struct{}),
		notifMap:    make(map[string]NotificationHandler),
		reqMap:      make(map[string]RequestHandler),
		CallTimeout: 3 * time.Second,
	}
	go c.readResponses()
	return c
}

// OnNotification 注册指定方法的通知处理器。
func (c *Client) OnNotification(method string, handler NotificationHandler) {
	c.notifMu.Lock()
	defer c.notifMu.Unlock()
	c.notifMap[method] = handler
}

// OnRequest 注册指定方法的反向请求处理器。
func (c *Client) OnRequest(method string, handler RequestHandler) {
	c.reqMu.Lock()
	defer c.reqMu.Unlock()
	c.reqMap[method] = handler
}

// Done 返回客户端生命周期完成通道。
func (c *Client) Done() <-chan struct{} { return c.done }

// Call 发送请求并等待响应结果。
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

// Notify 发送无需响应的通知消息。
func (c *Client) Notify(method string, params any) error {
	return c.send(jsonRPCNotification{JSONRPC: "2.0", Method: method, Params: params})
}

// Shutdown 关闭客户端并释放传输资源。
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
		// 1. 发送 shutdown 请求并等待响应
		// 注意：这里我们使用 Call，它会阻塞等待服务端的响应
		// 如果服务端在处理 shutdown 时崩溃，Call 可能会返回错误，但我们仍然继续发送 exit
		err := c.Call("shutdown", nil, nil)
		if err != nil {
			c.logger.Warn("LSP shutdown request failed", zap.Error(err))
		}

		// 2. 发送 exit 通知
		_ = c.Notify("exit", nil)

		// 3. 给予进程一小段缓冲时间让其自行清理并退出
		// 很多 LSP (如 pyright) 在收到 exit 后需要一点时间来清理资源
		time.Sleep(100 * time.Millisecond)
	}

	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.done)
		// 关闭 stdin 以解除可能阻塞在 Write 的 send 协程
		_ = c.stdin.Close()
	}
	c.mu.Unlock()

	if c.transport == nil {
		return nil
	}
	return c.transport.Stop()
}

// send 以 LSP Content-Length 帧格式发送消息。
// 使用独立 writeMu 锁序列化帧写入，不与 closed 检查共享 mu 锁，
// 避免 tcp/pipe 写阻塞时堵塞其他 goroutine 的 closed 检查。
func (c *Client) send(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}

	// 快速检查连接状态
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return fmt.Errorf("client is closed")
	}
	c.mu.Unlock()

	// 帧写入序列化（独立锁，不在 closed 锁内阻塞）
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := io.WriteString(c.stdin, fmt.Sprintf("Content-Length: %d\r\n\r\n", len(data))); err != nil {
		return err
	}
	_, err = c.stdin.Write(data)
	return err
}

// readResponses 持续读取并分发服务端消息。
func (c *Client) readResponses() {
	defer func() {
		if r := recover(); r != nil {
			c.logger.Warn("readResponses recovered from panic", zap.Any("recover", r))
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
					zap.String("value", value), zap.Error(err))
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

// SimulateServerExit 模拟语言服务器突然退出，用于测试重连场景。
// 会标记客户端已关闭并取消所有等待中的请求。
func (c *Client) SimulateServerExit() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.done)
	}
	c.mu.Unlock()
}
