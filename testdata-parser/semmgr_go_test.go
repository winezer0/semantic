package testsemmgr

import (
	"testing"

	"github.com/winezer0/semantic/semmgr"
	"go.uber.org/zap"
)

// ===== Go 测试（有 gopls 可用） =====

func TestGoEnrichment(t *testing.T) {
	logger := zap.NewNop()
	cfg := semmgr.DefaultConfig()

	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()

	// 确认 Go LSP 可用
	prov := mgr.ProviderForLanguage("go")
	if prov == nil || !prov.Available() {
		t.Skip("no Go LSP provider available")
	}
	t.Logf("  Go provider: %s, available: %v", prov.Name(), prov.Available())

	// 执行全流程解析+增强
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "go")
	if report == nil {
		t.Fatal("no report generated")
	}

	t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched, %.1f%% coverage",
		report.Summary.TotalConfirmed, report.Summary.TotalAdded,
		report.Summary.TotalRefuted, report.Summary.TotalEnriched,
		report.Summary.AvgCoverage)
}

// ===== TypeScript 测试 =====

func TestTypescriptEnrichment(t *testing.T) {
	if !hasProviderForLanguage("typescript") {
		t.Skip("no LSP provider for typescript available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "typescript")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== JavaScript 测试 =====

func TestJavascriptEnrichment(t *testing.T) {
	if !hasProviderForLanguage("javascript") {
		t.Skip("no LSP provider for javascript available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "javascript")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== Python 测试 =====

func TestPythonEnrichment(t *testing.T) {
	if !hasProviderForLanguage("python") {
		t.Skip("no LSP provider for python available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "python")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== Java 测试 =====

func TestJavaEnrichment(t *testing.T) {
	if !hasProviderForLanguage("java") {
		t.Skip("no LSP provider for java available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "java")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== Kotlin 测试 =====

func TestKotlinEnrichment(t *testing.T) {
	if !hasProviderForLanguage("kotlin") {
		t.Skip("no LSP provider for kotlin available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "kotlin")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== Rust 测试 =====

func TestRustEnrichment(t *testing.T) {
	if !hasProviderForLanguage("rust") {
		t.Skip("no LSP provider for rust available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "rust")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== PHP 测试 =====

func TestPHPEnrichment(t *testing.T) {
	if !hasProviderForLanguage("php") {
		t.Skip("no LSP provider for php available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "php")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== C# 测试 =====

func TestCsharpEnrichment(t *testing.T) {
	if !hasProviderForLanguage("csharp") {
		t.Skip("no LSP provider for csharp available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "csharp")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== C++ 测试 =====

func TestCppEnrichment(t *testing.T) {
	if !hasProviderForLanguage("cpp") {
		t.Skip("no LSP provider for cpp available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "cpp")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== C 测试 =====

func TestCEnrichment(t *testing.T) {
	if !hasProviderForLanguage("c") {
		t.Skip("no LSP provider for c available")
	}
	runner := newRealEnrichRunner()
	report := runner.runEnrichForLanguage(t, "c_lang")
	if report != nil {
		t.Logf("  summary: %d confirmed, %d added, %d refuted, %d enriched",
			report.Summary.TotalConfirmed, report.Summary.TotalAdded,
			report.Summary.TotalRefuted, report.Summary.TotalEnriched)
	}
}

// ===== 辅助函数 =====

// hasProviderForLanguage 检查是否有可用的 LSP Provider 支持指定语言
func hasProviderForLanguage(lang string) bool {
	logger := zap.NewNop()
	cfg := semmgr.DefaultConfig()
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()

	for _, p := range mgr.AllProviders() {
		if !p.Available() {
			continue
		}
		for _, l := range p.Languages() {
			if l == lang {
				return true
			}
		}
	}
	return false
}