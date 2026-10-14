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
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// 并发 fake 服务器，用于并发边界测试
// ---------------------------------------------------------------------------
// concurrentFakeServer 支持并发分发请求的 fake 服务器。
type concurrentFakeServer struct {
	*fakeLSPServer
	inFlight atomic.Int64
	peak     atomic.Int64
	outMu    sync.Mutex
	out      io.Writer
}

// newConcurrentFakeServer 创建支持并发处理的 fake 服务器。
func newConcurrentFakeServer() *concurrentFakeServer {
	return &concurrentFakeServer{fakeLSPServer: newFakeLSPServer()}
}

// runConcurrent 并发分发请求到注册的 handler。
func (s *concurrentFakeServer) runConcurrent(in *bufio.Reader, out io.Writer) {
	s.out = out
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
			s.fakeLSPServer.mu.Lock()
			s.fakeLSPServer.notifLog = append(s.fakeLSPServer.notifLog, probe.Method)
			s.fakeLSPServer.mu.Unlock()
			if s.fakeLSPServer.notifyHook != nil {
				s.fakeLSPServer.notifyHook(probe.Method)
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
		// 并发分发：每个请求在自己的 goroutine 中处理
		go func(reqID int64, method string, params json.RawMessage) {
			cur := s.inFlight.Add(1)
			for {
				old := s.peak.Load()
				if cur <= old || s.peak.CompareAndSwap(old, cur) {
					break
				}
			}
			resp := lspclientJSONRPCResponse{JSONRPC: "2.0", ID: reqID}
			if h, ok := s.fakeLSPServer.handlers[method]; ok {
				result, errResp := h(params)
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
				s.inFlight.Add(-1)
				return
			}
			s.outMu.Lock()
			_, _ = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n", len(data))
			_, _ = out.Write(data)
			s.outMu.Unlock()
			s.inFlight.Add(-1)
		}(req.ID, req.Method, req.Params)
	}
}

// providerWithConcurrentFakeServer 创建通过 pipe 连接到并发 fake 服务器的 Provider。
func providerWithConcurrentFakeServer(t *testing.T, server *concurrentFakeServer, languages []string, maxParallel int) (*Provider, func()) {
	t.Helper()
	c, serverIn, serverOut, cleanup := newPipedClient(t)
	go server.runConcurrent(serverIn, serverOut)
	p := NewProvider("fake-lsp", nil, languages, maxParallel, nil)
	p.client = c
	return p, cleanup
}

// =========================================================================
// 并发边界测试
// =========================================================================
// TestLSPProvider_EnrichConcurrencyBounded 验证 Enrich 阶段存在并发 hover 执行。
// enrichPhaseHover 使用文件级 + hover 级双信号量，均限制为 maxParallel，
// 因此单文件多节点场景峰值 ≤ maxParallel+1（1 个文件 goroutine + 最多 maxParallel 个 hover goroutine）。
func TestLSPProvider_EnrichConcurrencyBounded(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	var sb strings.Builder
	sb.WriteString("package main\n\n")
	g := graph_memory.New()
	const nNodes = 30
	for i := 0; i < nNodes; i++ {
		name := fmt.Sprintf("F%d", i)
		fmt.Fprintf(&sb, "func %s() {}\n", name)
		g.AddNode(&basetypes.Node{
			ID: lspTestNodeID(basetypes.KindFunction, name, "main.go", "go"), Kind: basetypes.KindFunction, Name: name,
			FilePath: "main.go", StartLine: 3 + i, EndLine: 3 + i, Language: "go",
		})
	}
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, "main.go"), []byte(sb.String()), 0o644))
	server := newConcurrentFakeServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		time.Sleep(5 * time.Millisecond) // 保持槽位以观察并发重叠
		return map[string]any{"contents": map[string]any{"kind": "plaintext", "value": "func F()"}}, nil
	})
	const maxParallel = 4
	p, cleanup := providerWithConcurrentFakeServer(t, server, []string{"go"}, maxParallel)
	defer cleanup()
	done := make(chan error, 1)
	go func() { _, err := p.Enrich(context.Background(), g, repoRoot); done <- err }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("Enrich timed out")
	}
	peak := int(server.peak.Load())
	// 文件信号量 + hover 信号量，单文件场景下峰值 ≤ maxParallel + 1
	require.LessOrEqual(t, peak, maxParallel+1,
		"峰值并发 hover (%d) 不得超过 maxParallel+1 (%d)", peak, maxParallel+1)
	require.Greater(t, peak, 1, "预期有并发执行，实际为串行")
}

// =========================================================================
// 文档生命周期测试
// =========================================================================
// TestLSPProvider_DocClosedEvenOnHoverError verifies paired notifications after failed hover requests.
// Enrichment phases independently open and close each document.
func TestLSPProvider_DocClosedEvenOnHoverError(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	g := graph_memory.New()
	const nFiles = 4
	for i := 0; i < nFiles; i++ {
		fn := fmt.Sprintf("f%d.go", i)
		require.NoError(t, os.WriteFile(
			filepath.Join(repoRoot, fn),
			[]byte("package main\n\nfunc F() {}\n"),
			0o644,
		))
		g.AddNode(&basetypes.Node{
			ID: lspTestNodeID(basetypes.KindFunction, "F", fn, "go"), Kind: basetypes.KindFunction, Name: "F",
			FilePath: fn, StartLine: 3, EndLine: 3, Language: "go",
		})
	}
	server := newConcurrentFakeServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		return nil, &lspclient.JSONRPCError{Code: -32603, Message: "internal error"}
	})
	p, cleanup := providerWithConcurrentFakeServer(t, server, []string{"go"}, 4)
	defer cleanup()
	done := make(chan error, 1)
	go func() { _, err := p.Enrich(context.Background(), g, repoRoot); done <- err }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("Enrich timed out")
	}
	// The ordered request is acknowledged only after preceding notifications have been recorded.
	require.NoError(t, p.client.Call("test/notificationsDrained", nil, nil))
	notifs := server.notifications()
	openCount, closeCount := 0, 0
	for _, n := range notifs {
		if n == "textDocument/didOpen" {
			openCount++
		}
		if n == "textDocument/didClose" {
			closeCount++
		}
	}
	require.Equal(t, openCount, closeCount,
		"each didOpen must have a didClose (opens=%d closes=%d)", openCount, closeCount)
	require.GreaterOrEqual(t, openCount, nFiles,
		"each file must be opened at least once (opens=%d files=%d)", openCount, nFiles)
}

// TestLSPProvider_EnrichDocLifecyclePaired verifies paired document notifications across files.
func TestLSPProvider_EnrichDocLifecyclePaired(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	g := graph_memory.New()
	const nFiles = 8
	for i := 0; i < nFiles; i++ {
		fn := fmt.Sprintf("f%d.go", i)
		require.NoError(t, os.WriteFile(
			filepath.Join(repoRoot, fn),
			[]byte("package main\n\nfunc F() {}\n"),
			0o644,
		))
		g.AddNode(&basetypes.Node{
			ID: lspTestNodeID(basetypes.KindFunction, "F", fn, "go"), Kind: basetypes.KindFunction, Name: "F",
			FilePath: fn, StartLine: 3, EndLine: 3, Language: "go",
		})
	}
	server := newConcurrentFakeServer()
	server.handle("textDocument/hover", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		time.Sleep(2 * time.Millisecond)
		return map[string]any{"contents": map[string]any{"kind": "plaintext", "value": "func F()"}}, nil
	})
	const maxParallel = 5
	p, cleanup := providerWithConcurrentFakeServer(t, server, []string{"go"}, maxParallel)
	defer cleanup()
	done := make(chan error, 1)
	go func() { _, err := p.Enrich(context.Background(), g, repoRoot); done <- err }()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(15 * time.Second):
		t.Fatal("Enrich timed out")
	}
	// Drain the ordered transport before asserting the server-side notification log.
	require.NoError(t, p.client.Call("test/notificationsDrained", nil, nil))
	notifs := server.notifications()
	openCount, closeCount := 0, 0
	for _, n := range notifs {
		if n == "textDocument/didOpen" {
			openCount++
		}
		if n == "textDocument/didClose" {
			closeCount++
		}
	}
	require.Equal(t, openCount, closeCount,
		"每个 didOpen 必须配对一个 didClose (opens=%d closes=%d)", openCount, closeCount)
	require.GreaterOrEqual(t, openCount, nFiles,
		"每个文件至少应有一次 didOpen (实际 opens=%d, files=%d)", openCount, nFiles)
}

// =========================================================================
// 重连测试（已迁移到 provider_hardening_test.go）
//
// provider_hardening_test.go 中已有以下重连测试：
//   - TestLSPProvider_ReconnectOnServerExit        ensureClient 级重连
//   - TestLSPProvider_ReconnectReopensCachedDocs   重连后重开缓存文档
//
// 注意：当前 request() 方法在持有 reconnectMu 锁期间调用 ensureClient()，
// 由于 ensureClient() 内部也尝试获取同一把锁（sync.Mutex 不可重入），
// 在并发 Enrich 流程中触发重连会导致死锁。该问题需在 request() 中修复。
// =========================================================================
