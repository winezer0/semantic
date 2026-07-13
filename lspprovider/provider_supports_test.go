package lspprovider

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/semantic/lspclient"
	"go.uber.org/zap"
)

// =========================================================================
// 静态能力测试
// =========================================================================

// TestSupports_StaticDefinition 验证静态 definitionProvider 能力检测。
func TestSupports_StaticDefinition(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.DefinitionProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/definition"))
	ok, kind := p.SupportsWithKind("textDocument/definition")
	require.True(t, ok)
	require.Equal(t, SupportsStatic, kind)
}

// TestSupports_StaticDefinitionBoolNonNil 验证 definitionProvider 设为 bool false 时，
// staticServerSupports 仅判断 != nil，因此任一非 nil 值均视为服务端声明了该能力。
func TestSupports_StaticDefinitionBoolNonNil(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.DefinitionProvider = false
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/definition"),
		"bool false 仍是 non-nil（字段已声明），staticServerSupports 只判断 != nil")
}

// TestSupports_StaticReferences 验证静态 referencesProvider 能力检测。
func TestSupports_StaticReferences(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.ReferencesProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/references"))
}

// TestSupports_StaticHover 验证静态 hoverProvider 能力检测。
func TestSupports_StaticHover(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/hover"))
}

// TestSupports_StaticImplementation 验证静态 implementationProvider 能力检测。
func TestSupports_StaticImplementation(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.ImplementationProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/implementation"))
}

// TestSupports_StaticCodeAction 验证静态 codeActionProvider 能力检测。
func TestSupports_StaticCodeAction(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.CodeActionProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/codeAction"))
}

// TestSupports_StaticExecuteCommand 验证 executeCommandProvider 能力检测。
func TestSupports_StaticExecuteCommand(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.ExecuteCommandProvider = &lspclient.ExecuteCommandOptions{
		Commands: []string{"java.apply.workspaceEdit"},
	}
	p.capsMu.Unlock()

	require.True(t, p.Supports("workspace/executeCommand"))
}

// TestSupports_StaticExecuteCommandNilCommands 验证 executeCommandProvider 即使无命令也视为支持。
func TestSupports_StaticExecuteCommandNilCommands(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.ExecuteCommandProvider = &lspclient.ExecuteCommandOptions{}
	p.capsMu.Unlock()

	require.True(t, p.Supports("workspace/executeCommand"),
		"非 nil 的 ExecuteCommandProvider 即视为支持")
}

// =========================================================================
// 层次结构能力测试
// =========================================================================

// TestSupports_CallHierarchy 验证调用层次相关方法的静态能力检测。
func TestSupports_CallHierarchy(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.CallHierarchyProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/prepareCallHierarchy"))
	require.True(t, p.Supports("callHierarchy/incomingCalls"))
	require.True(t, p.Supports("callHierarchy/outgoingCalls"))
}

// TestSupports_TypeHierarchy 验证类型层次相关方法的静态能力检测。
func TestSupports_TypeHierarchy(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.TypeHierarchyProvider = true
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/prepareTypeHierarchy"))
	require.True(t, p.Supports("typeHierarchy/supertypes"))
	require.True(t, p.Supports("typeHierarchy/subtypes"))
}

// =========================================================================
// 文档同步能力测试
// =========================================================================

// TestSupports_DocumentSync 验证文档同步相关通知的静态能力检测。
func TestSupports_DocumentSync(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.TextDocumentSync = 1 // Full sync mode
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/didOpen"))
	require.True(t, p.Supports("textDocument/didChange"))
	require.True(t, p.Supports("textDocument/didClose"))
}

// =========================================================================
// 动态能力测试
// =========================================================================

// TestSupports_DynamicCap 验证动态注册的能力被正确检测。
func TestSupports_DynamicCap(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.dynamicCaps["reg-1"] = lspclient.Registration{
		ID:     "reg-1",
		Method: "textDocument/foldingRange",
	}
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/foldingRange"))
	ok, kind := p.SupportsWithKind("textDocument/foldingRange")
	require.True(t, ok)
	require.Equal(t, SupportsDynamic, kind)
}

// TestSupports_DynamicCapHierarchy 验证层次结构的动态注册。
func TestSupports_DynamicCapHierarchy(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.dynamicCaps["reg-ch"] = lspclient.Registration{
		ID:     "reg-ch",
		Method: "callHierarchy/incomingCalls",
	}
	p.capsMu.Unlock()

	// 即使静态 caps 没有 CallHierarchyProvider,动态注册也可提供
	require.True(t, p.Supports("callHierarchy/incomingCalls"))
	ok, kind := p.SupportsWithKind("callHierarchy/incomingCalls")
	require.True(t, ok)
	require.Equal(t, SupportsDynamic, kind)
}

// TestSupports_DynamicMultipleMethods 验证多种方法的动态注册。
func TestSupports_DynamicMultipleMethods(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.dynamicCaps["reg-1"] = lspclient.Registration{ID: "reg-1", Method: "textDocument/documentSymbol"}
	p.dynamicCaps["reg-2"] = lspclient.Registration{ID: "reg-2", Method: "textDocument/formatting"}
	p.dynamicCaps["reg-3"] = lspclient.Registration{ID: "reg-3", Method: "textDocument/semanticTokens"}
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/documentSymbol"))
	require.True(t, p.Supports("textDocument/formatting"))
	require.True(t, p.Supports("textDocument/semanticTokens"))
	require.False(t, p.Supports("textDocument/rangeFormatting"))
}

// =========================================================================
// 组合能力测试（静态 + 动态同时有效）
// =========================================================================

// TestSupports_StaticAndDynamic 验证静态和动态能力共存的场景。
func TestSupports_StaticAndDynamic(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.dynamicCaps["reg-1"] = lspclient.Registration{ID: "reg-1", Method: "textDocument/hover"}
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/hover"))
	// SupportsWithKind 优先返回静态
	ok, kind := p.SupportsWithKind("textDocument/hover")
	require.True(t, ok)
	require.Equal(t, SupportsStatic, kind)
}

// =========================================================================
// 空值 / 边界测试
// =========================================================================

// TestSupports_EmptyMethod 验证空方法名返回 false。
func TestSupports_EmptyMethod(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	require.False(t, p.Supports(""))
	ok, kind := p.SupportsWithKind("")
	require.False(t, ok)
	require.Equal(t, SupportsKind(""), kind)
}

// TestSupports_NilCaps 验证 nil caps 时全部返回 false。
func TestSupports_NilCaps(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	// caps 初始为零值，各字段都是 nil

	methods := []string{
		"textDocument/definition",
		"textDocument/references",
		"textDocument/hover",
		"textDocument/implementation",
		"textDocument/codeAction",
		"workspace/executeCommand",
		"textDocument/prepareCallHierarchy",
		"callHierarchy/incomingCalls",
		"callHierarchy/outgoingCalls",
		"textDocument/prepareTypeHierarchy",
		"typeHierarchy/supertypes",
		"typeHierarchy/subtypes",
		"textDocument/didOpen",
		"textDocument/didChange",
		"textDocument/didClose",
	}
	for _, method := range methods {
		require.False(t, p.Supports(method), "nil caps 时 %s 应为 false", method)
	}
}

// TestSupports_UnknownMethod 验证未知方法名返回 false。
func TestSupports_UnknownMethod(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.capsMu.Unlock()

	require.False(t, p.Supports("textDocument/unknownMethod"))
	require.False(t, p.Supports("some/random/method"))
	require.False(t, p.Supports("initialize"))
}

// =========================================================================
// SupportsWithKind 针对性测试
// =========================================================================

// TestSupportsWithKind_AllStatics 验证所有静态能力返回 SupportsStatic。
func TestSupportsWithKind_AllStatics(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.DefinitionProvider = true
	p.caps.ReferencesProvider = true
	p.caps.HoverProvider = true
	p.caps.ImplementationProvider = true
	p.caps.CodeActionProvider = true
	p.caps.ExecuteCommandProvider = &lspclient.ExecuteCommandOptions{Commands: []string{"test"}}
	p.caps.CallHierarchyProvider = true
	p.caps.TypeHierarchyProvider = true
	p.caps.TextDocumentSync = 1
	p.capsMu.Unlock()

	tests := []struct {
		method string
	}{
		{"textDocument/definition"},
		{"textDocument/references"},
		{"textDocument/hover"},
		{"textDocument/implementation"},
		{"textDocument/codeAction"},
		{"workspace/executeCommand"},
		{"textDocument/prepareCallHierarchy"},
		{"callHierarchy/incomingCalls"},
		{"callHierarchy/outgoingCalls"},
		{"textDocument/prepareTypeHierarchy"},
		{"typeHierarchy/supertypes"},
		{"typeHierarchy/subtypes"},
		{"textDocument/didOpen"},
		{"textDocument/didChange"},
		{"textDocument/didClose"},
	}
	for _, tt := range tests {
		ok, kind := p.SupportsWithKind(tt.method)
		require.True(t, ok, "method=%s 应支持", tt.method)
		require.Equal(t, SupportsStatic, kind, "method=%s kind 应为 static", tt.method)
	}
}

// =========================================================================
// staticServerSupports 单元测试
// =========================================================================

// TestStaticServerSupports_NilCaps 验证 nil caps 参数返回 false。
func TestStaticServerSupports_NilCaps(t *testing.T) {
	require.False(t, staticServerSupports(nil, "textDocument/hover"))
	require.False(t, staticServerSupports(nil, "textDocument/definition"))
}

// TestStaticServerSupports_EmptyCaps 验证零值 caps 全部返回 false。
func TestStaticServerSupports_EmptyCaps(t *testing.T) {
	caps := &lspclient.ServerCapabilities{}
	require.False(t, staticServerSupports(caps, "textDocument/hover"))
	require.False(t, staticServerSupports(caps, "textDocument/definition"))
	require.False(t, staticServerSupports(caps, "textDocument/references"))
	require.False(t, staticServerSupports(caps, "textDocument/implementation"))
	require.False(t, staticServerSupports(caps, "textDocument/codeAction"))
	require.False(t, staticServerSupports(caps, "workspace/executeCommand"))
	require.False(t, staticServerSupports(caps, "textDocument/prepareCallHierarchy"))
	require.False(t, staticServerSupports(caps, "textDocument/prepareTypeHierarchy"))
	require.False(t, staticServerSupports(caps, "textDocument/didOpen"))
}

// TestStaticServerSupports_NonBoolCap 验证 map/struct 类型的 capability 值也视为支持。
func TestStaticServerSupports_NonBoolCap(t *testing.T) {
	// LSP 协议中部分 capability 字段既可以是 bool，也可以是选项对象
	// 例如 definitionProvider 可以是 true 或 DefinitionOptions{}
	// staticServerSupports 只要字段 != nil 即视为支持
	caps := &lspclient.ServerCapabilities{
		DefinitionProvider: map[string]any{"linkSupport": true},
	}
	require.True(t, staticServerSupports(caps, "textDocument/definition"))
}

// =========================================================================
// staticCapBool 单元测试
// =========================================================================

// TestStaticCapBool 验证 staticCapBool 的各种输入。
func TestStaticCapBool(t *testing.T) {
	require.False(t, staticCapBool(nil))
	require.True(t, staticCapBool(true))
	require.False(t, staticCapBool(false), "bool false 表示 LSP 服务端显式声明不支持该能力")
	require.True(t, staticCapBool("any string"))
	require.True(t, staticCapBool(map[string]any{"key": "val"}))
	require.True(t, staticCapBool(42))
}

// =========================================================================
// 真实场景模拟测试
// =========================================================================

// TestSupports_JdtlsLikeScenario 模拟 jdtls 场景：静态提供 hover/definition，动态注册 callHierarchy。
func TestSupports_JdtlsLikeScenario(t *testing.T) {
	p := NewProvider("jdtls", nil, []string{"java"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.caps.DefinitionProvider = true
	p.caps.ReferencesProvider = true
	p.caps.ImplementationProvider = true
	p.caps.CodeActionProvider = true
	p.capsMu.Unlock()

	// 静态能力立即可用
	require.True(t, p.Supports("textDocument/hover"))
	require.True(t, p.Supports("textDocument/definition"))

	// callHierarchy 尚未注册
	require.False(t, p.Supports("textDocument/prepareCallHierarchy"))

	// 模拟 jdtls 延迟推送注册
	p.capsMu.Lock()
	p.dynamicCaps["jdtls-ch"] = lspclient.Registration{
		ID:     "jdtls-ch",
		Method: "textDocument/prepareCallHierarchy",
	}
	p.capsMu.Unlock()

	require.True(t, p.Supports("textDocument/prepareCallHierarchy"),
		"动态注册后 callHierarchy 应可用")
}

// TestSupports_TsserverLikeScenario 模拟 tsserver 场景：动态注册 typeHierarchy。
func TestSupports_TsserverLikeScenario(t *testing.T) {
	p := NewProvider("tsserver", nil, []string{"typescript"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.caps.DefinitionProvider = true
	p.caps.ReferencesProvider = true
	p.capsMu.Unlock()

	require.False(t, p.Supports("textDocument/prepareTypeHierarchy"))

	// 模拟 tsserver 推送注册
	params := json.RawMessage(`{
		"registrations": [
			{"id": "ts-th", "method": "textDocument/prepareTypeHierarchy"},
			{"id": "ts-th-super", "method": "typeHierarchy/supertypes"},
			{"id": "ts-th-sub", "method": "typeHierarchy/subtypes"}
		]
	}`)
	p.applyRegistrations(params)

	require.True(t, p.Supports("textDocument/prepareTypeHierarchy"))
	require.True(t, p.Supports("typeHierarchy/supertypes"))
	require.True(t, p.Supports("typeHierarchy/subtypes"))
}

// TestSupports_ApplyAndUnapplyDynamicCaps 验证动态能力的注册与注销全流程。
func TestSupports_ApplyAndUnapplyDynamicCaps(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())

	// 注册
	regParams := json.RawMessage(`{
		"registrations": [
			{"id": "reg-a", "method": "textDocument/documentLink"},
			{"id": "reg-b", "method": "textDocument/inlayHint"}
		]
	}`)
	p.applyRegistrations(regParams)
	require.True(t, p.Supports("textDocument/documentLink"))
	require.True(t, p.Supports("textDocument/inlayHint"))

	// 注销 reg-a
	unregParams := json.RawMessage(`{
		"unregisterations": [
			{"id": "reg-a", "method": "textDocument/documentLink"}
		]
	}`)
	p.applyUnregistrations(unregParams)
	require.False(t, p.Supports("textDocument/documentLink"))
	require.True(t, p.Supports("textDocument/inlayHint"), "reg-b 仍应可用")

	// 注销 reg-b
	unregParams2 := json.RawMessage(`{
		"unregisterations": [
			{"id": "reg-b", "method": "textDocument/inlayHint"}
		]
	}`)
	p.applyUnregistrations(unregParams2)
	require.False(t, p.Supports("textDocument/inlayHint"))
}

// =========================================================================
// 并发安全测试
// =========================================================================

// TestSupports_ConcurrentReads 验证 Supports 的并发读安全。
func TestSupports_ConcurrentReads(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.caps.DefinitionProvider = true
	p.dynamicCaps["reg-1"] = lspclient.Registration{ID: "reg-1", Method: "textDocument/documentLink"}
	p.capsMu.Unlock()

	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				_ = p.Supports("textDocument/hover")
				_ = p.Supports("textDocument/definition")
				_ = p.Supports("textDocument/documentLink")
				_, _ = p.SupportsWithKind("textDocument/hover")
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
}

// TestSupports_ConcurrentReadWrite 验证 Supports 读与动态注册写的并发安全。
func TestSupports_ConcurrentReadWrite(t *testing.T) {
	p := NewProvider("test-lsp", nil, []string{"go"}, 0, zap.NewNop())
	p.capsMu.Lock()
	p.caps.HoverProvider = true
	p.capsMu.Unlock()

	done := make(chan struct{})
	// 写协程
	go func() {
		for j := 0; j < 50; j++ {
			params := json.RawMessage(`{"registrations":[{"id":"r-` + string(rune('0'+j%10)) + `","method":"textDocument/docLink"}]}`)
			p.applyRegistrations(params)
		}
		done <- struct{}{}
	}()
	// 读协程
	for i := 0; i < 4; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				_ = p.Supports("textDocument/hover")
				_ = p.Supports("textDocument/docLink")
				_, _ = p.SupportsWithKind("textDocument/hover")
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 5; i++ {
		<-done
	}
}
