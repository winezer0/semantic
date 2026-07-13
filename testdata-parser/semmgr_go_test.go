package testsemmgr

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// ===================== Manager 适配 =====================

// NewManager 创建用于测试的 Manager（含优先级选择逻辑）
func NewManager(cfg semtypes.Config, logger *zap.Logger) *mockManager {
	return &mockManager{
		config:      cfg,
		logger:      logger,
		lastResults: make(map[string]*semtypes.EnrichResult),
		healthCache: make(map[string]error),
	}
}

type mockManager struct {
	config      semtypes.Config
	providers   []semtypes.Provider
	logger      *zap.Logger
	lastResults map[string]*semtypes.EnrichResult
	healthCache map[string]error
}

func (m *mockManager) RegisterProvider(p semtypes.Provider) {
	m.providers = append(m.providers, p)
}

// selectProvidersByPriority 按语言筛选优先级最高的可用 Provider
func (m *mockManager) selectProvidersByPriority() map[string]semtypes.Provider {
	// 构建配置优先级映射
	configPriority := make(map[string]int)
	for _, lsp := range m.config.LSP {
		if lsp.Enabled {
			configPriority[lsp.Name] = lsp.Priority
		}
	}

	// 按语言分组：每个语言选优先级最高的 Provider
	langBest := make(map[string]semtypes.Provider)
	langPriority := make(map[string]int)

	for _, p := range m.providers {
		if !p.Available() {
			continue
		}
		priority := 99 // 默认低优先级
		if cp, ok := configPriority[p.Name()]; ok {
			priority = cp
		}
		for _, lang := range p.Languages() {
			existing, has := langPriority[lang]
			if !has || priority < existing {
				langPriority[lang] = priority
				langBest[lang] = p
			}
		}
	}
	return langBest
}

func (m *mockManager) EnrichAll(g memstore.Store, roots map[string]string) ([]*semtypes.EnrichResult, error) {
	if !m.config.Enabled {
		return nil, nil
	}
	// 使用优先级选择逻辑
	langProviders := m.selectProvidersByPriority()
	if len(langProviders) == 0 {
		// 降级：如果没有配置优先级，直接运行所有可用 Provider
		for _, p := range m.providers {
			if p.Available() {
				langProviders["__fallback__"] = p
			}
		}
	}

	var results []*semtypes.EnrichResult
	for lang, p := range langProviders {
		for repoName, repoRoot := range roots {
			result, err := p.Enrich(g, repoRoot)
			if err != nil {
				continue
			}
			if result != nil {
				result.Language = lang
				results = append(results, result)
				m.lastResults[p.Name()] = result
			}
			_ = repoName
		}
	}
	return results, nil
}

func (m *mockManager) ProviderForLanguage(lang string) semtypes.Provider {
	best := m.selectProvidersByPriority()
	if p, ok := best[lang]; ok {
		return p
	}
	return nil
}

// ===================== Go 语义增强测试 =====================

func TestGoEnrichment(t *testing.T) {
	walkAndEnrich(t, "go", enrichmentTestConfig{
		providerName: "mock-gopls",
		providerLang: "go",
	})
}

// ===================== Go 语义增强边验证测试 =====================

func TestGoEnrichment_EdgeVerification(t *testing.T) {
	// 模拟增强行为：验证图中的调用边并进行确认
	mockEnrich := func(g memstore.Store, root string) (*semtypes.EnrichResult, error) {
		result := &semtypes.EnrichResult{
			Provider: "mock-gopls",
			Language: "go",
		}

		// 统计可增强的节点
		for _, n := range g.AllNodes() {
			if isEnrichableNodeKind(n.Kind) {
				result.SymbolsTotal++
			}
		}

		// 对调用边进行确认
		for _, e := range g.AllEdges() {
			if e.Kind == basetypes.EdgeCalls && e.Confidence < 1.0 {
				e.Confidence = 1.0
				e.ConfidenceLabel = "EXTRACTED"
				if e.Meta == nil {
					e.Meta = make(map[string]any)
				}
				e.Meta["semantic_source"] = "mock-gopls"
				result.EdgesConfirmed++
			}
		}

		// 对接口实现进行确认
		for _, e := range g.AllEdges() {
			if e.Kind == basetypes.EdgeImplements && e.Confidence < 1.0 {
				e.Confidence = 1.0
				e.ConfidenceLabel = "EXTRACTED"
				if e.Meta == nil {
					e.Meta = make(map[string]any)
				}
				e.Meta["semantic_source"] = "mock-gopls"
				result.EdgesConfirmed++
			}
		}

		result.SymbolsCovered = result.SymbolsTotal
		if result.SymbolsTotal > 0 {
			result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
		}
		return result, nil
	}

	walkAndEnrich(t, "go", enrichmentTestConfig{
		providerName:  "mock-gopls",
		providerLang:  "go",
		mockEnrichFn:  mockEnrich,
	})
}

func isEnrichableNodeKind(kind basetypes.NodeKind) bool {
	return kind == basetypes.KindFunction ||
		kind == basetypes.KindMethod ||
		kind == basetypes.KindType ||
		kind == basetypes.KindInterface ||
		kind == basetypes.KindVariable
}

// ===================== TypeScript 语义增强测试 =====================

func TestTypescriptEnrichment(t *testing.T) {
	walkAndEnrich(t, "typescript", enrichmentTestConfig{
		providerName: "mock-tsserver",
		providerLang: "typescript",
	})
}

// ===================== JavaScript 语义增强测试 =====================

func TestJavascriptEnrichment(t *testing.T) {
	walkAndEnrich(t, "javascript", enrichmentTestConfig{
		providerName: "mock-javascript",
		providerLang: "javascript",
	})
}

// ===================== Python 语义增强测试 =====================

func TestPythonEnrichment(t *testing.T) {
	walkAndEnrich(t, "python", enrichmentTestConfig{
		providerName: "mock-pyright",
		providerLang: "python",
	})
}

// ===================== Java 语义增强测试 =====================

func TestJavaEnrichment(t *testing.T) {
	walkAndEnrich(t, "java", enrichmentTestConfig{
		providerName: "mock-jdtls",
		providerLang: "java",
	})
}

// ===================== Kotlin 语义增强测试 =====================

func TestKotlinEnrichment(t *testing.T) {
	walkAndEnrich(t, "kotlin", enrichmentTestConfig{
		providerName: "mock-kotlin",
		providerLang: "kotlin",
	})
}

// ===================== PHP 语义增强测试 =====================

func TestPHPEnrichment(t *testing.T) {
	walkAndEnrich(t, "php", enrichmentTestConfig{
		providerName: "mock-php",
		providerLang: "php",
	})
}

// ===================== Rust 语义增强测试 =====================

func TestRustEnrichment(t *testing.T) {
	walkAndEnrich(t, "rust", enrichmentTestConfig{
		providerName: "mock-rust-analyzer",
		providerLang: "rust",
	})
}

// ===================== C# (CSharp) 语义增强测试 =====================

func TestCsharpEnrichment(t *testing.T) {
	walkAndEnrich(t, "csharp", enrichmentTestConfig{
		providerName: "mock-csharp",
		providerLang: "csharp",
	})
}

// ===================== C++ 语义增强测试 =====================

func TestCppEnrichment(t *testing.T) {
	walkAndEnrich(t, "cpp", enrichmentTestConfig{
		providerName: "mock-cpp",
		providerLang: "cpp",
	})
}

// ===================== C 语义增强测试 =====================

func TestCEnrichment(t *testing.T) {
	walkAndEnrich(t, "c_lang", enrichmentTestConfig{
		providerName: "mock-c",
		providerLang: "c",
	})
}

// ===================== Manager 调度测试 =====================

func TestManager_ProviderPriority(t *testing.T) {
	logger := zap.NewNop()
	cfg := semtypes.Config{
		Enabled: true,
		LSP: []semtypes.LSPProviderConfig{
			{
				ProviderConfigEntry: semtypes.ProviderConfigEntry{
					Name:     "high-priority", Priority: 1, Enabled: true,
				},
				Languages: []string{"go"},
			},
			{
				ProviderConfigEntry: semtypes.ProviderConfigEntry{
					Name: "low-priority", Priority: 2, Enabled: true,
				},
				Languages: []string{"go"},
			},
		},
	}

	mgr := NewManager(cfg, logger)

	highCalled := false
	lowCalled := false

	mgr.RegisterProvider(&mockEnrichProvider{
		name:      "high-priority",
		languages: []string{"go"},
		available: true,
		enrichFunc: func(g memstore.Store, root string) (*semtypes.EnrichResult, error) {
			highCalled = true
			return &semtypes.EnrichResult{Provider: "high-priority", Language: "go"}, nil
		},
	})
	mgr.RegisterProvider(&mockEnrichProvider{
		name:      "low-priority",
		languages: []string{"go"},
		available: true,
		enrichFunc: func(g memstore.Store, root string) (*semtypes.EnrichResult, error) {
			lowCalled = true
			return &semtypes.EnrichResult{Provider: "low-priority", Language: "go"}, nil
		},
	})

	g := memstore.NewMemoryStore(nil, nil)
	roots := map[string]string{"default": "/tmp/test"}
	_, err := mgr.EnrichAll(g, roots)
	if err != nil {
		t.Fatalf("EnrichAll failed: %v", err)
	}

	if !highCalled {
		t.Error("high-priority provider should run")
	}
	if lowCalled {
		t.Error("low-priority provider should NOT run (only high-priority should execute)")
	}
}

func TestManager_UnavailableProvider(t *testing.T) {
	logger := zap.NewNop()
	cfg := semtypes.Config{
		Enabled: true,
		LSP: []semtypes.LSPProviderConfig{
			{
				ProviderConfigEntry: semtypes.ProviderConfigEntry{
					Name: "unavailable", Priority: 1, Enabled: true,
				},
				Languages: []string{"go"},
			},
		},
	}

	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockEnrichProvider{
		name:      "unavailable",
		languages: []string{"go"},
		available: false,
	})

	g := memstore.NewMemoryStore(nil, nil)
	roots := map[string]string{"default": "/tmp/test"}
	results, err := mgr.EnrichAll(g, roots)
	if err != nil {
		t.Fatalf("EnrichAll failed: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results for unavailable provider, got %d", len(results))
	}
}

func TestManager_DisabledEnrichment(t *testing.T) {
	logger := zap.NewNop()
	cfg := semtypes.Config{Enabled: false}

	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockEnrichProvider{
		name:      "test",
		languages: []string{"go"},
		available: true,
	})

	g := memstore.NewMemoryStore(nil, nil)
	roots := map[string]string{"default": "/tmp/test"}
	results, err := mgr.EnrichAll(g, roots)
	if err != nil {
		t.Fatalf("EnrichAll failed: %v", err)
	}
	if results != nil {
		t.Error("expected nil results when enrichment is disabled")
	}
}