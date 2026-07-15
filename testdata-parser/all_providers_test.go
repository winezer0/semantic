package testsemmgr

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/scip"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes"
	"go.uber.org/zap"
)

// ===================== TSTypes 测试 =====================

func TestDataJavaTSTypes(t *testing.T) { testTSTypes(t, "java", "java-types") }
func TestDataPythonTSTypes(t *testing.T) { testTSTypes(t, "python", "python-types") }
func TestDataTsTSTypes(t *testing.T) { testTSTypes(t, "ts", "typescript-types") }
func TestDataJsTSTypes(t *testing.T) { testTSTypes(t, "js", "typescript-types") }
func TestDataPhpTSTypes(t *testing.T) { testTSTypes(t, "php", "php-types") }
func TestDataRustTSTypes(t *testing.T) { testTSTypes(t, "rust", "rust-types") }

func testTSTypes(t *testing.T, langDir, providerName string) {
	logger := zap.NewNop()
	cfg := semtypes.Config{Enabled: true, TSTypes: tstypes.DefaultConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	provider := tstypes.NewProviderFromConfig(&semtypes.TSTypesProviderConfig{
		ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: providerName, Enabled: true},
	}, logger)
	if provider == nil || !provider.Available() {
		t.Skip("TSTypes provider " + providerName + " not available")
	}
	mgr.RegisterProvider(provider)

	absRoot := filepath.Join("..", "testdata", langDir)
	nodes, edges := parseDir(t, "..", langDir)
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
	if err != nil { t.Logf("err: %v", err) }
	if len(results) == 0 { t.Skip("TSTypes no results for " + langDir) }

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	rdir := filepath.Join("..", "testdata-parser", "reports", langDir, "tstypes")
	writeJSON(t, rdir, "summary.json", summary)
	t.Logf("[%s/tstypes] added=%d removed=%d upgraded=%d", langDir, len(diff.Added), len(diff.Removed), len(diff.Updated))
}

// ===================== SCIP 测试 =====================

func TestDataGoSCIP(t *testing.T) {
	tmp, err := os.MkdirTemp("", "scip-go-*")
	if err != nil { t.Fatal(err) }
	defer os.RemoveAll(tmp)

	cmd := exec.Command("go", "mod", "init", "example.com/t")
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("go mod init failed: %s", out)
	}

	srcDir := filepath.Join(tmp, "src")
	copyTestdata(t, filepath.Join("..", "testdata", "go"), srcDir)

	logger := zap.NewNop()
	abs := srcDir
	nodes, edges := parseDir(t, tmp, "src")
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	cfg := semtypes.Config{Enabled: true}
	cfg.SCIP = []semtypes.SCIPProviderConfig{
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-go", Enabled: true},
			Command: "scip-go", Languages: []string{"go"}},
	}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	if scip.NewProviderFromConfig(&cfg.SCIP[0], 120, logger) == nil { t.Skip("scip-go nil") }

	results, rerr := mgr.EnrichAll(g, map[string]string{"": abs})
	if rerr != nil { t.Logf("err: %v", rerr) }
	if len(results) == 0 { t.Skip("scip-go no results") }

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	rdir := filepath.Join("..", "testdata-parser", "reports", "go", "scip")
	writeJSON(t, rdir, "summary.json", summary)
	t.Logf("[go/scip] added=%d removed=%d upgraded=%d UNRS: %d→%d", len(diff.Added), len(diff.Removed), len(diff.Updated), countUNRS(before), countUNRS(after))
}

// ===================== GoAnalysis 测试 =====================

func TestDataGoAnalysis(t *testing.T) {
	tmp, err := os.MkdirTemp("", "analysis-go-*")
	if err != nil { t.Fatal(err) }
	defer os.RemoveAll(tmp)

	cmd := exec.Command("go", "mod", "init", "example.com/t2")
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("go mod init failed: %s", out)
	}

	srcDir := filepath.Join(tmp, "src")
	copyTestdata(t, filepath.Join("..", "testdata", "go"), srcDir)

	logger := zap.NewNop()
	abs := srcDir
	nodes, edges := parseDir(t, tmp, "src")
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	cfg := semtypes.Config{Enabled: true}
	cfg.GoAnalysis = goanalysis.DefaultConfigs()
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	if mgr.GoAnalysisProvider() == nil { t.Skip("goanalysis nil") }

	results, rerr := mgr.EnrichAll(g, map[string]string{"": abs})
	if rerr != nil { t.Logf("err: %v", rerr) }
	if len(results) == 0 { t.Skip("goanalysis no results") }

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	rdir := filepath.Join("..", "testdata-parser", "reports", "go", "analysis")
	writeJSON(t, rdir, "summary.json", summary)
	t.Logf("[go/analysis] added=%d removed=%d upgraded=%d UNRS: %d→%d", len(diff.Added), len(diff.Removed), len(diff.Updated), countUNRS(before), countUNRS(after))
}

// ===================== LSP 其他语言测试 =====================

func TestDataJavaLSP(t *testing.T) { testLSP(t, "java", "jdtls") }
func TestDataPythonLSP(t *testing.T) { testLSP(t, "python", "pyright") }
func TestDataKotlinLSP(t *testing.T) { testLSP(t, "kotlin", "kotlin-language-server") }
func TestDataCppLSP(t *testing.T) { testLSP(t, "cpp", "clangd") }
func TestDataCLSP(t *testing.T) { testLSP(t, "c", "clangd") }

func testLSP(t *testing.T, langDir, providerName string) {
	logger := zap.NewNop()
	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	has := false
	for _, p := range mgr.AllProviders() {
		if p.Available() { has = true; break }
	}
	if !has { t.Skip("no LSP provider for " + langDir) }

	absRoot := filepath.Join("..", "testdata", langDir)
	nodes, edges := parseDir(t, "..", langDir)
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
	if err != nil { t.Logf("err: %v", err) }
	if len(results) == 0 { t.Skip("LSP no results for " + langDir) }

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	rdir := filepath.Join("..", "testdata-parser", "reports", langDir, "lsp")
	writeJSON(t, rdir, "summary.json", summary)
	t.Logf("[%s/lsp] added=%d removed=%d upgraded=%d UNRS: %d→%d", langDir, len(diff.Added), len(diff.Removed), len(diff.Updated), countUNRS(before), countUNRS(after))
}

// ===================== 辅助函数 =====================

func copyTestdata(t *testing.T, src, dst string) {
	t.Helper()
	filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() { return nil }
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		os.MkdirAll(filepath.Dir(target), 0755)
		data, _ := os.ReadFile(path)
		return os.WriteFile(target, data, 0644)
	})
}

func countUNRS(edges []*basetypes.Edge) int {
	count := 0
	for _, e := range edges {
		if e != nil && (strings.HasPrefix(e.From, "UNRS::") || strings.HasPrefix(e.To, "UNRS::")) {
			count++
		}
	}
	return count
}