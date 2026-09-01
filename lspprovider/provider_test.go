package lspprovider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/testgraph"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// 测试用的 fake LSP 服务器，模拟语言服务器行为。
type fakeLSPServer struct {
	handlers   map[string]func(params json.RawMessage) (any, *lspclient.JSONRPCError)
	mu         sync.Mutex
	notifLog   []string
	notifyHook func(method string)
}

// newFakeLSPServer 创建新的 fake LSP 服务器。
func newFakeLSPServer() *fakeLSPServer {
	return &fakeLSPServer{handlers: make(map[string]func(json.RawMessage) (any, *lspclient.JSONRPCError))}
}

// handle 注册方法处理器。
func (f *fakeLSPServer) handle(method string, fn func(params json.RawMessage) (any, *lspclient.JSONRPCError)) {
	f.handlers[method] = fn
}

// notifications 返回接收到的通知列表副本。
func (f *fakeLSPServer) notifications() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.notifLog))
	copy(out, f.notifLog)
	return out
}

// run 从 in 读取 JSON-RPC 帧，分发到 handler，将响应写入 out。
func (f *fakeLSPServer) run(in *bufio.Reader, out io.Writer) {
	for {
		body, ok := readFramed(in)
		if !ok {
			return
		}
		var probe struct {
			Method string `json:"method"`
			ID     *int64 `json:"id,omitempty"`
		}
		if err := json.Unmarshal(body, &probe); err != nil {
			continue
		}
		if probe.ID == nil {
			f.mu.Lock()
			f.notifLog = append(f.notifLog, probe.Method)
			f.mu.Unlock()
			if f.notifyHook != nil {
				f.notifyHook(probe.Method)
			}
			continue
		}
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			continue
		}
		resp := lspclientJSONRPCResponse{JSONRPC: "2.0", ID: req.ID}
		if h, ok := f.handlers[req.Method]; ok {
			result, errResp := h(req.Params)
			if errResp != nil {
				resp.Error = errResp
			} else if result != nil {
				raw, err := json.Marshal(result)
				if err != nil {
					resp.Error = &lspclient.JSONRPCError{Code: -32603, Message: "marshal: " + err.Error()}
				} else {
					resp.Result = raw
				}
			}
		} else {
			resp.Result = json.RawMessage("null")
		}
		data, err := json.Marshal(resp)
		if err != nil {
			continue
		}
		_, _ = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n", len(data))
		_, _ = out.Write(data)
	}
}

// lspclientJSONRPCResponse 是 JSON-RPC 响应的编组结构。
type lspclientJSONRPCResponse struct {
	JSONRPC string                  `json:"jsonrpc"`
	ID      int64                   `json:"id"`
	Result  json.RawMessage         `json:"result,omitempty"`
	Error   *lspclient.JSONRPCError `json:"error,omitempty"`
}

// readFramed 从 bufio.Reader 解析 Content-Length 帧报文体。
func readFramed(r *bufio.Reader) ([]byte, bool) {
	contentLength := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, false
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(line, "Content-Length:") {
			contentLength, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Content-Length:")))
		}
	}
	if contentLength < 0 {
		return nil, false
	}
	body := make([]byte, contentLength)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, false
	}
	return body, true
}

// providerWithFakeServer 创建通过 pipe 连接到 fake 服务器的 Provider。
func providerWithFakeServer(t *testing.T, server *fakeLSPServer, languages []string) (*Provider, func()) {
	t.Helper()
	c, serverIn, serverOut, cleanup := newPipedClient(t)
	go server.run(serverIn, serverOut)
	p := NewProvider("fake-lsp", nil, languages, 0, nil)
	p.client = c
	return p, cleanup
}

// newPipedClient 创建通过 io.Pipe 连接的 Client 和服务器读写端。
func newPipedClient(t *testing.T) (client *lspclient.Client, serverIn *bufio.Reader, serverOut io.Writer, cleanup func()) {
	t.Helper()
	clientStdinR, clientStdinW := io.Pipe()
	clientStdoutR, clientStdoutW := io.Pipe()
	c := lspclient.NewClientFromPipes(clientStdinW, bufio.NewReader(clientStdoutR), nil)
	cleanup = func() {
		_ = clientStdinW.Close()
		_ = clientStdoutW.Close()
		_ = clientStdinR.Close()
		_ = clientStdoutR.Close()
	}
	return c, bufio.NewReader(clientStdinR), clientStdoutW, cleanup
}

// TestLSPProvider_EnrichesNodeMetaFromHover 验证 hover 阶段能正确将 semantic_type 写入节点元数据。
func TestLSPProvider_EnrichesNodeMetaFromHover(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	server := newFakeLSPServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		return map[string]any{"contents": map[string]any{"kind": "plaintext", "value": "func F() string"}}, nil
	})
	p, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: lspTestNodeID(basetypes.KindFunction, "F", "main.go", "go"), Kind: basetypes.KindFunction, Name: "F",
		FilePath: "main.go", StartLine: 3, EndLine: 3, Language: "go",
	})
	done := make(chan error, 1)
	go func() { _, err := p.Enrich(context.Background(), g, repoRoot); done <- err }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Enrich timed out")
	}
	node := testgraph.Node(context.Background(), g, lspTestNodeID(basetypes.KindFunction, "F", "main.go", "go"))
	require.NotNil(t, node.Meta)
	require.Equal(t, "func F() string", node.Meta[basetypes.MetaSemanticType])
	require.Equal(t, "lsp-fake-lsp", node.Meta[basetypes.MetaSemanticSource])
	require.Contains(t, server.notifications(), "textDocument/didOpen")
}

// TestLSPProvider_FiltersByLanguage 验证不同语言节点被正确过滤。
func TestLSPProvider_FiltersByLanguage(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.py"),
		[]byte("def f(): return 1\n"),
		0o644,
	))
	hoverCalls := 0
	server := newFakeLSPServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		hoverCalls++
		return nil, nil
	})
	p, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: lspTestNodeID(basetypes.KindFunction, "f", "main.py", "python"), Kind: basetypes.KindFunction, Name: "f",
		FilePath: "main.py", StartLine: 1, EndLine: 1, Language: "python",
	})
	done := make(chan error, 1)
	go func() { _, err := p.Enrich(context.Background(), g, repoRoot); done <- err }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Enrich timed out")
	}
	require.Zero(t, hoverCalls, "非匹配语言不应查询 hover")
	require.NotContains(t, server.notifications(), "textDocument/didOpen")
}

// TestLSPProvider_Supports_StaticCaps 验证静态能力检测。
func TestLSPProvider_Supports_StaticCaps(t *testing.T) {
	t.Parallel()
	server := newFakeLSPServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		return map[string]any{"contents": map[string]any{"kind": "plaintext", "value": "func F()"}}, nil
	})
	p, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	// 模拟 caps
	p.capsMu.Lock()
	p.caps.DefinitionProvider = true
	p.caps.ReferencesProvider = true
	p.caps.HoverProvider = true
	p.caps.ImplementationProvider = true
	p.capsMu.Unlock()
	require.True(t, p.Supports("textDocument/definition"))
	require.True(t, p.Supports("textDocument/references"))
	require.True(t, p.Supports("textDocument/hover"))
	require.True(t, p.Supports("textDocument/implementation"))
	require.False(t, p.Supports("textDocument/codeAction"))
	require.False(t, p.Supports("workspace/executeCommand"))
	require.False(t, p.Supports("callHierarchy"))
	require.False(t, p.Supports("typeHierarchy"))
}

// TestLSPProvider_Supports_NilCaps 验证空能力检测全部返回 false。
func TestLSPProvider_Supports_NilCaps(t *testing.T) {
	t.Parallel()
	p := NewProvider("nil-lsp", nil, []string{"go"}, 0, nil)
	for _, method := range []string{"textDocument/definition", "textDocument/references", "textDocument/hover", "textDocument/implementation", "textDocument/codeAction", "workspace/executeCommand", "callHierarchy", "typeHierarchy"} {
		require.False(t, p.Supports(method), "nil caps 时 %s 应为 false", method)
	}
}

func lspTestNodeID(kind basetypes.NodeKind, name, filePath, language string) string {
	return basetypes.ToNode{NodeKind: kind, Name: name, FilePath: filePath, Language: language, IsResolved: true}.ToNodeID()
}

// TestLSPProvider_Supports_IsServerExitError 验证服务端退出错误的识别。
func TestLSPProvider_IsServerExitError(t *testing.T) {
	t.Parallel()
	require.True(t, isServerExitError(fmt.Errorf("LSP server exited")))
	require.True(t, isServerExitError(fmt.Errorf("write |1: broken pipe")))
	require.True(t, isServerExitError(fmt.Errorf("read tcp: connection reset by peer")))
	require.True(t, isServerExitError(fmt.Errorf("client is closed")))
	require.False(t, isServerExitError(nil))
	require.False(t, isServerExitError(&lspclient.JSONRPCError{Code: -32603, Message: "internal error"}))
}
