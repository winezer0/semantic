package lspprovider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"go.uber.org/zap"
)

// ---------------------------------------------------------------------------
// 测试辅助函数
// ---------------------------------------------------------------------------

// seedRepo 创建包含 n 个 main.go 节点和一个写入了源码的临时仓库。
func seedRepo(t *testing.T, n int) (string, *graph_memory.MemoryStore) {
	t.Helper()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	g := graph_memory.New()
	for i := 0; i < n; i++ {
		g.AddNode(&basetypes.Node{
			ID:        fmt.Sprintf("main.go::F%d", i),
			Kind:      basetypes.KindFunction,
			Name:      fmt.Sprintf("F%d", i),
			FilePath:  "main.go",
			StartLine: 3,
			EndLine:   3,
			Language:  "go",
		})
	}
	return repoRoot, g
}

// instrumentedServer 记录通知统计的 fake 服务器。
type instrumentedServer struct {
	*fakeLSPServer
	openCount  atomic.Int64
	closeCount atomic.Int64
}

// newInstrumentedServer 创建带统计能力的 fake 服务器。
func newInstrumentedServer() *instrumentedServer {
	s := &instrumentedServer{fakeLSPServer: newFakeLSPServer()}
	s.fakeLSPServer.notifyHook = func(method string) {
		if method == "textDocument/didOpen" {
			s.openCount.Add(1)
		}
		if method == "textDocument/didClose" {
			s.closeCount.Add(1)
		}
	}
	return s
}

// stats 返回当前服务器的 didOpen/didClose 统计。
func (s *instrumentedServer) stats() (opens, closes int) {
	return int(s.openCount.Load()), int(s.closeCount.Load())
}

// providerWithInstrumentedServer 创建通过 pipe 连接的 Provider，使用 instrumented 服务器。
func providerWithInstrumentedServer(t *testing.T, server *instrumentedServer, languages []string) (*Provider, func()) {
	t.Helper()
	c, in, out, cleanup := newPipedClient(t)
	go server.run(in, out)
	p := NewProvider("fake-lsp", nil, languages, 2, zap.NewNop())
	p.client = c
	return p, cleanup
}

// waitInstrumentedOpenCount 等待 didOpen 计数达到目标值。
func waitInstrumentedOpenCount(t *testing.T, s *instrumentedServer, want int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if int(s.openCount.Load()) >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for didOpen count to reach %d (current: %d)", want, s.openCount.Load())
}

// waitInstrumentedCloseCount 等待 didClose 计数达到目标值。
func waitInstrumentedCloseCount(t *testing.T, s *instrumentedServer, want int) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if int(s.closeCount.Load()) >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for didClose count to reach %d (current: %d)", want, s.closeCount.Load())
}

// ---------------------------------------------------------------------------
// 引用计数测试——多次 Acquire/Release 行为
// ---------------------------------------------------------------------------

// TestLSPProvider_DocRefCounting 验证文档引用计数：多次 Acquire 只发一次 didOpen，最后一次 Release 才发 didClose。
func TestLSPProvider_DocRefCounting(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	server := newInstrumentedServer()
	p, cleanup := providerWithInstrumentedServer(t, server, []string{"go"})
	defer cleanup()

	h1, err := p.AcquireDoc(repoRoot, "main.go")
	require.NoError(t, err)
	h2, err := p.AcquireDoc(repoRoot, "main.go")
	require.NoError(t, err)

	waitInstrumentedOpenCount(t, server, 1)
	opens, closes := server.stats()
	require.Equal(t, 1, opens, "两次 Acquire 只应发送一次 didOpen")
	require.Equal(t, 0, closes)

	require.NoError(t, p.ReleaseDoc(h1))
	opens, closes = server.stats()
	require.Equal(t, 1, opens)
	require.Equal(t, 0, closes, "首次 Release 不应关闭文档")

	require.NoError(t, p.ReleaseDoc(h2))
	waitInstrumentedCloseCount(t, server, 1)
	opens, closes = server.stats()
	require.Equal(t, 1, opens)
	require.Equal(t, 1, closes, "最后一次 Release 应关闭文档")
}

// ---------------------------------------------------------------------------
// 重连测试——服务退出后的请求级重连
// ---------------------------------------------------------------------------

// TestLSPProvider_ReconnectOnServerExit 验证服务退出后 ensureClient 触发重连。
func TestLSPProvider_ReconnectOnServerExit(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	repoRoot, _ = filepath.Abs(repoRoot)

	server1 := newInstrumentedServer()
	p, cleanup := providerWithInstrumentedServer(t, server1, []string{"go"})
	defer cleanup()

	var reconnects atomic.Int64
	deadClient := p.client
	deadClient.SimulateServerExit()

	origConnect := p.connectOnce
	p.connectOnce = func(absRoot string) error {
		reconnects.Add(1)
		c2, in2, out2, cl2 := newPipedClient(t)
		t.Cleanup(cl2)
		server2 := newInstrumentedServer()
		go server2.run(in2, out2)
		p.installClientHooks(c2)
		_ = c2.Notify("initialized", struct{}{})
		p.client = c2
		return nil
	}
	t.Cleanup(func() { p.connectOnce = origConnect })

	err := p.ensureClient(repoRoot)
	require.NoError(t, err)
	require.NotNil(t, p.client)
	require.GreaterOrEqual(t, int(reconnects.Load()), 1, "服务退出后应触发重连")
}

// TestLSPProvider_ReconnectReopensCachedDocs 验证重连后新服务端收到缓存文档的 didOpen。
func TestLSPProvider_ReconnectReopensCachedDocs(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	repoRoot, _ = filepath.Abs(repoRoot)

	server1 := newInstrumentedServer()
	p, cleanup := providerWithInstrumentedServer(t, server1, []string{"go"})
	defer cleanup()

	// 先打开文档，使其进入运行时缓存
	_, err := p.AcquireDoc(repoRoot, "main.go")
	require.NoError(t, err)

	// 杀死客户端并替换连接钩子
	p.client.SimulateServerExit()

	server2 := newInstrumentedServer()
	origConnect := p.connectOnce
	p.connectOnce = func(absRoot string) error {
		c2, in2, out2, cl2 := newPipedClient(t)
		t.Cleanup(cl2)
		go server2.run(in2, out2)
		p.installClientHooks(c2)
		_ = c2.Notify("initialized", struct{}{})
		p.client = c2
		return nil
	}
	t.Cleanup(func() { p.connectOnce = origConnect })

	err = p.ensureClient(repoRoot)
	require.NoError(t, err)

	// 验证 server2 收到了 didOpen 通知（重连后重新打开缓存文档）
	found := false
	for i := 0; i < 100; i++ {
		for _, n := range server2.notifications() {
			if n == "textDocument/didOpen" {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.True(t, found, "重连后 server2 必须收到 textDocument/didOpen")
}

// ---------------------------------------------------------------------------
// 并发安全测试
// ---------------------------------------------------------------------------

// TestLSPProvider_ConcurrentHoverNoPanic 验证多个 goroutine 同时查询 hover 不出现竞争。
func TestLSPProvider_ConcurrentHoverNoPanic(t *testing.T) {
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

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := p.Hover(repoRoot, "main.go", 2, 0)
			require.NoError(t, err)
			require.NotNil(t, result)
		}()
	}
	wg.Wait()
}

// TestLSPProvider_ConcurrentAcquireRelease_NoDeadlock 验证并发 acquire/release 无死锁。
func TestLSPProvider_ConcurrentAcquireRelease_NoDeadlock(t *testing.T) {
	t.Parallel()
	repoRoot := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(repoRoot, "main.go"),
		[]byte("package main\n\nfunc F() string { return \"hi\" }\n"),
		0o644,
	))
	server := newFakeLSPServer()
	p, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, err := p.AcquireDoc(repoRoot, "main.go")
			require.NoError(t, err)
			require.NoError(t, p.ReleaseDoc(h))
		}()
	}
	wg.Wait()
}
