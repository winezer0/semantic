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
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// ===================== JSON Report Types =====================

type jsonEnrichFileResult struct {
	File           string  `json:"file"`
	Lang           string  `json:"lang"`
	Provider       string  `json:"provider"`
	NodesTotal     int     `json:"nodes_total"`
	EdgesTotal     int     `json:"edges_total"`
	EdgesConfirmed int     `json:"edges_confirmed"`
	EdgesAdded     int     `json:"edges_added"`
	EdgesRefuted   int     `json:"edges_refuted"`
	NodesEnriched  int     `json:"nodes_enriched"`
	SymbolsCovered int     `json:"symbols_covered"`
	SymbolsTotal   int     `json:"symbols_total"`
	CoveragePct    float64 `json:"coverage_pct"`
	DurationMs     int64   `json:"duration_ms"`
	Status         string  `json:"status"` // "ok", "skip", "error"
	Error          string  `json:"error,omitempty"`
}

type jsonEnrichReport struct {
	Language    string                 `json:"language"`
	Files       []jsonEnrichFileResult `json:"files"`
	Pass        bool                   `json:"pass"`
	GeneratedAt string                 `json:"generated_at"`
	Summary     jsonEnrichSummary      `json:"summary"`
}

type jsonEnrichSummary struct {
	TotalFiles     int     `json:"total_files"`
	OkFiles        int     `json:"ok_files"`
	SkipFiles      int     `json:"skip_files"`
	FailFiles      int     `json:"fail_files"`
	TotalNodes     int     `json:"total_nodes"`
	TotalEdges     int     `json:"total_edges"`
	TotalConfirmed int     `json:"total_confirmed"`
	TotalAdded     int     `json:"total_added"`
	TotalRefuted   int     `json:"total_refuted"`
	TotalEnriched  int     `json:"total_enriched"`
	AvgCoverage    float64 `json:"avg_coverage"`
}

// ===================== Real Enrichment Runner =====================

type realEnrichRunner struct {
	reg    *tsmgr.Registry
	logger *zap.Logger
}

func newRealEnrichRunner() *realEnrichRunner {
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()
	return &realEnrichRunner{
		reg:    reg,
		logger: zap.NewNop(),
	}
}

// runEnrichForLanguage 针对单语言执行 解析 → Manager创建 → 增强 全流程
func (r *realEnrichRunner) runEnrichForLanguage(t *testing.T, relDir string) *jsonEnrichReport {
	t.Helper()

	// 1. 选择 testdata 子目录
	subDir := "basedemo"
	if strings.Contains(strings.ToLower(relDir), "fulldemo") {
		subDir = "fulldemo"
	}
	root := filepath.Join("..", "testdata", subDir, relDir)
	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("testdata dir %s: %v", relDir, err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", root)
	}
	absRoot, _ := filepath.Abs(root)

	report := jsonEnrichReport{
		Language:    relDir,
		Files:       []jsonEnrichFileResult{},
		GeneratedAt: time.Now().Format("2006-01-02 15:04:05"),
		Pass:        true,
	}

	// 2. 解析所有文件
	allNodes := make([]*basetypes.Node, 0)
	allEdges := make([]*basetypes.Edge, 0)
	fileResults := make(map[string]*basetypes.ExtractionResult)

	filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		src, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Logf("  [SKIP] %s: read error: %v", relPath(root, path), rerr)
			return nil
		}
		lang, ok := r.reg.DetectLanguageContent(path, src)
		if !ok {
			t.Logf("  [SKIP] %s: unknown language", relPath(root, path))
			report.Files = append(report.Files, jsonEnrichFileResult{
				File: relPath(root, path), Status: "skip", Error: "unknown language",
			})
			return nil
		}
		extractor, ok := r.reg.GetByLanguage(lang)
		if !ok {
			t.Logf("  [SKIP] %s: no extractor", relPath(root, path))
			report.Files = append(report.Files, jsonEnrichFileResult{
				File: relPath(root, path), Status: "skip", Error: "no extractor",
			})
			return nil
		}
		absPath, _ := filepath.Abs(path)
		result, xerr := extractor.Extract(absPath, src)
		if xerr != nil {
			t.Logf("  [SKIP] %s: parse error: %v", relPath(root, path), xerr)
			report.Files = append(report.Files, jsonEnrichFileResult{
				File: relPath(root, path), Status: "skip", Error: xerr.Error(),
			})
			return nil
		}
		if result == nil || len(result.Nodes) == 0 {
			t.Logf("  [SKIP] %s: no nodes", relPath(root, path))
			report.Files = append(report.Files, jsonEnrichFileResult{
				File: relPath(root, path), Status: "skip", Error: "no nodes",
			})
			return nil
		}
		// 将 FilePath 转为相对于 absRoot 的相对路径（enrichment 需要）
		relFilePath, _ := filepath.Rel(absRoot, absPath)
		relFilePath = filepath.ToSlash(relFilePath)
		for _, n := range result.Nodes {
			n.FilePath = relFilePath
		}
		allNodes = append(allNodes, result.Nodes...)
		allEdges = append(allEdges, result.Edges...)
		fileResults[relPath(root, path)] = result
		return nil
	})

	if len(allNodes) == 0 {
		report.Pass = false
		return &report
	}

	// 3. 创建 LSP-only 配置的 semmgr Manager（不包含 go-types/goanalysis/SCIP）
	lspCfg := semmgr.DefaultConfig()
	lspCfg.GoAnalysis = nil       // 禁用 go/types 编译器级分析
	lspCfg.SCIP = nil              // 禁用 SCIP 离线索引
	lspCfg.TSTypes = nil           // 禁用 tstypes 进程内分析
	// 仅保留 LSP 服务
	logger := r.logger
	mgr := semmgr.NewManager(lspCfg, logger)
	mgr.RegisterBuiltinProviders()

	// 4. 执行语义增强
	roots := map[string]string{"basedemo": absRoot}
	startTime := time.Now()
	enrichResults, enrichErr := mgr.EnrichAllWithData(allNodes, allEdges, roots)
	totalDuration := time.Since(startTime).Milliseconds()

	if enrichErr != nil {
		t.Logf("  [ENRICH ERROR] %v", enrichErr)
	}

	// 5. 构建 Provider → EnrichResult 映射
	providerResults := make(map[string]*semtypes.EnrichResult)
	if enrichResults != nil {
		for _, r := range enrichResults {
			if r != nil {
				providerResults[r.Provider] = r
			}
		}
	}

	// 6. 汇总每个文件的统计信息
	fileStatus := "ok"
	fileError := ""
	if enrichErr != nil {
		fileStatus = "error"
		fileError = enrichErr.Error()
	}

	for filePath, result := range fileResults {
		fr := jsonEnrichFileResult{
			File:       filePath,
			Lang:       relDir,
			NodesTotal: len(result.Nodes),
			EdgesTotal: len(result.Edges),
			Status:     fileStatus,
			Error:      fileError,
		}

		// 从增强结果中聚合统计数据
		for prov, er := range providerResults {
			fr.Provider = prov
			if fr.Lang == "" {
				fr.Lang = er.Language
			}
			fr.EdgesConfirmed += er.EdgesConfirmed
			fr.EdgesAdded += er.EdgesAdded
			fr.EdgesRefuted += er.EdgesRefuted
			fr.NodesEnriched += er.NodesEnriched
			fr.SymbolsCovered += er.SymbolsCovered
			fr.SymbolsTotal += er.SymbolsTotal
			if fr.DurationMs == 0 {
				fr.DurationMs = er.DurationMs
			}
		}
		if fr.DurationMs == 0 {
			fr.DurationMs = totalDuration
		}
		if fr.SymbolsTotal > 0 {
			fr.CoveragePct = float64(fr.SymbolsCovered) / float64(fr.SymbolsTotal) * 100
		}
		report.Files = append(report.Files, fr)

		// 运行断言
		if enrichErr == nil {
			runAssertions(t, relDir, filePath, result)
		}
	}

	// 7. 计算汇总统计
	summary := jsonEnrichSummary{TotalFiles: len(report.Files)}
	for _, f := range report.Files {
		switch f.Status {
		case "ok":
			summary.OkFiles++
		case "skip":
			summary.SkipFiles++
		default:
			summary.FailFiles++
		}
		summary.TotalNodes += f.NodesTotal
		summary.TotalEdges += f.EdgesTotal
		summary.TotalConfirmed += f.EdgesConfirmed
		summary.TotalAdded += f.EdgesAdded
		summary.TotalRefuted += f.EdgesRefuted
		summary.TotalEnriched += f.NodesEnriched
		if f.CoveragePct > 0 {
			summary.AvgCoverage += f.CoveragePct
		}
	}
	if summary.OkFiles > 0 {
		summary.AvgCoverage /= float64(summary.OkFiles)
	}
	report.Summary = summary

	if summary.FailFiles > 0 || summary.OkFiles == 0 {
		report.Pass = false
	}

	// 8. 输出 JSON 报告
	jsonDir := filepath.Join("..", "testdata-parser-results")
	os.MkdirAll(jsonDir, 0755)
	jsonPath := filepath.Join(jsonDir, relDir+"-enrich.json")
	jdata, _ := json.MarshalIndent(report, "", "  ")
	os.WriteFile(jsonPath, jdata, 0644)

	// 9. 打印摘要
	t.Logf("=== %s enrichment ===", relDir)
	t.Logf("    files: %d ok, %d skip, %d fail",
		summary.OkFiles, summary.SkipFiles, summary.FailFiles)
	t.Logf("    nodes: %d, edges: %d", summary.TotalNodes, summary.TotalEdges)
	t.Logf("    confirmed: %d, added: %d, refuted: %d, enriched: %d",
		summary.TotalConfirmed, summary.TotalAdded,
		summary.TotalRefuted, summary.TotalEnriched)
	t.Logf("    avg coverage: %.1f%%, duration: %dms",
		summary.AvgCoverage, totalDuration)
	t.Logf("    JSON: %s", jsonPath)

	return &report
}

func relPath(root, full string) string {
	r, _ := filepath.Rel(root, full)
	return filepath.ToSlash(r)
}

// nodeKindSummary 统计节点类型分布
func nodeKindSummary(nodes []*basetypes.Node) string {
	m := map[string]int{}
	for _, n := range nodes {
		m[string(n.Kind)]++
	}
	var parts []string
	for k, v := range m {
		parts = append(parts, k)
		_ = v
	}
	return strings.Join(parts, " ")
}