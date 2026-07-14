package testsemmgr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes"
	"go.uber.org/zap"
)

// ===================== Provider 类型 =====================

type providerType string

const (
	ptTSTypes    providerType = "tstypes"
	ptGoAnalysis providerType = "goanalysis"
	ptSCIP       providerType = "scip"
	ptLSP        providerType = "lsp"
)

// providerReport 单 Provider 类型测试报告
type providerReport struct {
	ProviderType providerType `json:"provider_type"`
	ProviderName string       `json:"provider_name"`
	Language     string       `json:"language"`
	Supported    bool         `json:"supported"`
	SkipReason   string       `json:"skip_reason,omitempty"`

	// 解析阶段
	ParseFiles int `json:"parse_files"`
	ParseNodes int `json:"parse_nodes"`
	ParseEdges int `json:"parse_edges"`

	// 增强阶段
	EdgesConfirmed int     `json:"edges_confirmed"`
	EdgesAdded     int     `json:"edges_added"`
	EdgesRefuted   int     `json:"edges_refuted"`
	NodesEnriched  int     `json:"nodes_enriched"`
	SymbolsCovered int     `json:"symbols_covered"`
	SymbolsTotal   int     `json:"symbols_total"`
	CoveragePct    float64 `json:"coverage_pct"`
	DurationMs     int64   `json:"duration_ms"`

	// 评估
	CapabilityMatch string `json:"capability_match"` // full / partial / none
	Issues          string `json:"issues,omitempty"`
}

// providerSuiteReport 全部 Provider 类型对比报告
type providerSuiteReport struct {
	GeneratedAt string                     `json:"generated_at"`
	Language    string                     `json:"language"`
	TestDataDir string                     `json:"test_data_dir"`
	Reports     map[string]*providerReport `json:"reports"`
	Comparison  providerComparison         `json:"comparison"`
}

type providerComparison struct {
	BestConfirmed string `json:"best_confirmed"`
	BestAdded     string `json:"best_added"`
	BestCoverage  string `json:"best_coverage"`
	BestEnriched  string `json:"best_enriched"`
}

// ===================== 测试入口 =====================

func TestProviderComparison_Go(t *testing.T) {
	runProviderComparison(t, "go")
}

// ===================== 核心引擎 =====================

func runProviderComparison(t *testing.T, langDir string) {
	t.Helper()

	// 1. 解析测试数据
	root := filepath.Join("..", "testdata", "basedemo", langDir)
	absRoot, _ := filepath.Abs(root)
	nodes, edges, parseFiles := parseTestData(t, root, absRoot)

	if len(nodes) == 0 {
		t.Fatal("no nodes parsed")
	}

	report := providerSuiteReport{
		GeneratedAt: time.Now().Format("2006-01-02 15:04:05"),
		Language:    langDir,
		TestDataDir: absRoot,
		Reports:     make(map[string]*providerReport),
	}

	// 2. 逐个 Provider 类型执行增强
	runTSTypes(t, nodes, edges, absRoot, &report)
	runGoAnalysis(t, nodes, edges, absRoot, &report)
	runSCIP(t, nodes, edges, absRoot, &report)
	runLSP(t, nodes, edges, absRoot, &report)

	// 3. 生成对比
	report.Comparison = buildComparison(report.Reports)

	// 4. 输出 JSON
	jsonDir := filepath.Join("..", "testdata-parser-results", "provider-comparison")
	os.MkdirAll(jsonDir, 0755)
	jsonPath := filepath.Join(jsonDir, langDir+".json")
	jdata, _ := json.MarshalIndent(report, "", "  ")
	os.WriteFile(jsonPath, jdata, 0644)

	// 5. 打印摘要
	t.Logf("\n=== Provider Comparison: %s ===", langDir)
	t.Logf("    Parsed: %d files, %d nodes, %d edges", parseFiles, len(nodes), len(edges))
	for _, r := range report.Reports {
		status := "✅"
		if r.SkipReason != "" {
			status = "⏭️"
		}
		t.Logf("    %s %-12s confirmed=%-4d added=%-4d enriched=%-3d coverage=%.1f%% match=%s",
			status, r.ProviderType,
			r.EdgesConfirmed, r.EdgesAdded, r.NodesEnriched,
			r.CoveragePct, r.CapabilityMatch)
	}
	c := report.Comparison
	t.Logf("    Best: confirmed=%s added=%s coverage=%s enriched=%s",
		c.BestConfirmed, c.BestAdded, c.BestCoverage, c.BestEnriched)
	t.Logf("    JSON: %s", jsonPath)
}

// ===================== 解析 =====================

func parseTestData(t *testing.T, root, absRoot string) ([]*basetypes.Node, []*basetypes.Edge, int) {
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()

	var allNodes []*basetypes.Node
	var allEdges []*basetypes.Edge
	fileCount := 0

	filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return nil
		}
		src, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		lang, ok := reg.DetectLanguageContent(path, src)
		if !ok {
			return nil
		}
		extractor, ok := reg.GetByLanguage(lang)
		if !ok {
			return nil
		}
		absPath, _ := filepath.Abs(path)
		result, xerr := extractor.Extract(absPath, src)
		if xerr != nil || result == nil || len(result.Nodes) == 0 {
			return nil
		}
		relFilePath, _ := filepath.Rel(absRoot, absPath)
		relFilePath = filepath.ToSlash(relFilePath)
		for _, n := range result.Nodes {
			n.FilePath = relFilePath
		}
		allNodes = append(allNodes, result.Nodes...)
		allEdges = append(allEdges, result.Edges...)
		fileCount++
		return nil
	})

	return allNodes, allEdges, fileCount
}

// ===================== Provider 执行器 =====================

func runTSTypes(t *testing.T, nodes []*basetypes.Node, edges []*basetypes.Edge, absRoot string, report *providerSuiteReport) {
	r := &providerReport{
		ProviderType: ptTSTypes,
		Language:     report.Language,
		ParseNodes:   len(nodes),
		ParseEdges:   len(edges),
	}

	// 创建 TSTypes-only Manager
	cfg := semtypes.Config{
		Enabled: true,
		TSTypes: tstypes.DefaultConfigs(),
	}
	logger := zap.NewNop()
	mgr := semmgr.NewManager(cfg, logger)
	for _, p := range tstypes.DefaultProviders(logger) {
		mgr.RegisterProvider(p)
	}

	start := time.Now()
	results, err := mgr.EnrichAllWithData(nodes, edges, map[string]string{"default": absRoot})
	r.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		r.SkipReason = err.Error()
		report.Reports["tstypes"] = r
		return
	}

	aggregateResults(r, results)
	r.CapabilityMatch = assessCapability(r, "tstypes")
	report.Reports["tstypes"] = r
}

func runGoAnalysis(t *testing.T, nodes []*basetypes.Node, edges []*basetypes.Edge, absRoot string, report *providerSuiteReport) {
	r := &providerReport{
		ProviderType: ptGoAnalysis,
		Language:     report.Language,
		ParseNodes:   len(nodes),
		ParseEdges:   len(edges),
	}

	// 检查 go 二进制
	cfg := semtypes.Config{
		Enabled:    true,
		GoAnalysis: goanalysis.DefaultConfigs(),
	}
	logger := zap.NewNop()
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()

	// 检查 GoAnalysis 是否可用
	p := mgr.GoAnalysisProvider()
	if p == nil || !p.Available() {
		r.SkipReason = "goanalysis provider not available"
		report.Reports["goanalysis"] = r
		return
	}

	start := time.Now()
	results, err := mgr.EnrichAllWithData(nodes, edges, map[string]string{"default": absRoot})
	r.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		r.SkipReason = err.Error()
		report.Reports["goanalysis"] = r
		return
	}

	aggregateResults(r, results)
	r.CapabilityMatch = assessCapability(r, "goanalysis")
	report.Reports["goanalysis"] = r
}

func runSCIP(t *testing.T, nodes []*basetypes.Node, edges []*basetypes.Edge, absRoot string, report *providerSuiteReport) {
	r := &providerReport{
		ProviderType: ptSCIP,
		Language:     report.Language,
		ParseNodes:   len(nodes),
		ParseEdges:   len(edges),
	}

	// 只启用 SCIP（且只在 Go 下启用 scip-go）
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{
				ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-go", Priority: 1, Enabled: true},
				Command:             "scip-go",
				Languages:           []string{"go"},
				HealthCheck:         []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
			},
		},
	}
	logger := zap.NewNop()
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()

	// 检查是否有 SCIP provider 注册
	hasSCIP := false
	for _, p := range mgr.AllProviders() {
		if strings.HasPrefix(p.Name(), "scip") && p.Available() {
			hasSCIP = true
			break
		}
	}
	if !hasSCIP {
		r.SkipReason = "no scip provider available (scip-go not found)"
		report.Reports["scip"] = r
		return
	}

	start := time.Now()
	results, err := mgr.EnrichAllWithData(nodes, edges, map[string]string{"default": absRoot})
	r.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		r.SkipReason = err.Error()
		report.Reports["scip"] = r
		return
	}

	aggregateResults(r, results)
	r.CapabilityMatch = assessCapability(r, "scip")
	report.Reports["scip"] = r
}

func runLSP(t *testing.T, nodes []*basetypes.Node, edges []*basetypes.Edge, absRoot string, report *providerSuiteReport) {
	r := &providerReport{
		ProviderType: ptLSP,
		Language:     report.Language,
		ParseNodes:   len(nodes),
		ParseEdges:   len(edges),
	}

	// 只启用 LSP
	cfg := semtypes.Config{
		Enabled: true,
		LSP:     lspprovider.DefaultLSPConfigs(),
	}
	logger := zap.NewNop()
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()

	// 检查是否有可用 LSP
	hasLSP := false
	for _, p := range mgr.AllProviders() {
		if p.Available() {
			hasLSP = true
			break
		}
	}
	if !hasLSP {
		r.SkipReason = "no LSP provider available"
		report.Reports["lsp"] = r
		return
	}

	start := time.Now()
	results, err := mgr.EnrichAllWithData(nodes, edges, map[string]string{"default": absRoot})
	r.DurationMs = time.Since(start).Milliseconds()

	if err != nil {
		r.SkipReason = err.Error()
		report.Reports["lsp"] = r
		return
	}

	aggregateResults(r, results)
	r.CapabilityMatch = assessCapability(r, "lsp")
	report.Reports["lsp"] = r
}

// ===================== 辅助函数 =====================

func aggregateResults(r *providerReport, results []*semtypes.EnrichResult) {
	for _, res := range results {
		if res == nil {
			continue
		}
		r.ProviderName = res.Provider
		r.EdgesConfirmed += res.EdgesConfirmed
		r.EdgesAdded += res.EdgesAdded
		r.EdgesRefuted += res.EdgesRefuted
		r.NodesEnriched += res.NodesEnriched
		r.SymbolsCovered += res.SymbolsCovered
		r.SymbolsTotal += res.SymbolsTotal
	}
	if r.SymbolsTotal > 0 {
		r.CoveragePct = float64(r.SymbolsCovered) / float64(r.SymbolsTotal) * 100
	}
}

// assessCapability 评估 Provider 功能是否符合预期
func assessCapability(r *providerReport, pt string) string {
	switch pt {
	case "tstypes":
		// TSTypes: 补充型，AST 级别，预期产生边确认/新增但数量较少
		if r.EdgesConfirmed+r.EdgesAdded > 0 {
			return "partial" // 有边处理但不会太多
		}
		if r.NodesEnriched > 0 {
			return "partial"
		}
		return "none"

	case "goanalysis":
		// GoAnalysis: 编译器级，预期大量边确认/新增 + 节点富化
		if r.EdgesConfirmed+r.EdgesAdded > 50 && r.CoveragePct > 50 {
			return "full"
		}
		if r.EdgesConfirmed+r.EdgesAdded > 0 {
			return "partial"
		}
		return "none"

	case "scip":
		// SCIP: 离线索引，预期大量边确认/新增
		if r.EdgesConfirmed+r.EdgesAdded > 50 {
			return "full"
		}
		if r.EdgesConfirmed+r.EdgesAdded > 0 {
			return "partial"
		}
		return "none"

	case "lsp":
		// LSP: 在线查询，预期大量边确认/新增 + 节点富化
		if r.EdgesConfirmed+r.EdgesAdded > 50 && r.CoveragePct > 50 {
			return "full"
		}
		if r.EdgesConfirmed+r.EdgesAdded > 0 {
			return "partial"
		}
		return "none"

	default:
		return "unknown"
	}
}

func buildComparison(reports map[string]*providerReport) providerComparison {
	c := providerComparison{}
	bestConfirmed := ""
	bestAdded := ""
	bestCoverage := ""
	bestEnriched := ""
	maxConfirmed := 0
	maxAdded := 0
	maxCoverage := 0.0
	maxEnriched := 0

	for name, r := range reports {
		if r.SkipReason != "" {
			continue
		}
		if r.EdgesConfirmed > maxConfirmed {
			maxConfirmed = r.EdgesConfirmed
			bestConfirmed = name
		}
		if r.EdgesAdded > maxAdded {
			maxAdded = r.EdgesAdded
			bestAdded = name
		}
		if r.CoveragePct > maxCoverage {
			maxCoverage = r.CoveragePct
			bestCoverage = name
		}
		if r.NodesEnriched > maxEnriched {
			maxEnriched = r.NodesEnriched
			bestEnriched = name
		}
	}
	c.BestConfirmed = bestConfirmed
	c.BestAdded = bestAdded
	c.BestCoverage = bestCoverage
	c.BestEnriched = bestEnriched
	return c
}

// ===================== 各 Provider 独立测试 =====================

func TestProvider_TSTypes(t *testing.T) {
	runProviderComparison(t, "go")
}

func TestProvider_GoAnalysis(t *testing.T) {
	runProviderComparison(t, "go")
}

func TestProvider_SCIP(t *testing.T) {
	runProviderComparison(t, "go")
}

func TestProvider_LSP(t *testing.T) {
	runProviderComparison(t, "go")
}