package testsemmgr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes"
	"go.uber.org/zap"
)

func TestDataGoTSTypes(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	repoRoot := repoRootDir(t)
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true}
	mgr := semmgr.NewManager(cfg, logger)
	t.Cleanup(func() { mgr.Close() })

	// 手动注册 go-types 补充型 Provider(不依赖 cfg.TSTypes 配置)
	provider := tstypes.NewProviderFromConfig(&semtypes.TSTypesProviderConfig{
		ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "go-types", Enabled: true},
	}, logger)
	if provider == nil || !provider.Available() {
		t.Skip("TSTypes provider go-types not available")
	}
	mgr.RegisterProvider(provider)

	absRoot := filepath.Join(repoRoot, "testdata", "go")
	nodes, edges := parseDir(t, repoRoot, "go")
	t.Logf("Parsed: %d nodes, %d edges", len(nodes), len(edges))
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
	if err != nil {
		t.Logf("EnrichAll err: %v", err)
	}
	if len(results) == 0 {
		t.Skip("TSTypes no results for go")
	}

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("[go/tstypes] added=%d removed=%d updated=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d updated=%d",
			s.Kind, s.Added, s.Removed, s.Updated)
	}

	outDir := filepath.Join(repoRoot, "testdata-parser", "reports", "go", "tstypes")
	writeArtifactsBaseTSTypes(t, outDir, "go-tstypes", before, after, diff, summary)

	// TSTypes for Go 是 stub 实现(Suptertypes=nil),预期不产出语义边
	// Go 的接口实现检测由 LSP/GoAnalysis 层提供
	t.Log("TSTypes Go: stub implementation, no semantic edges expected")
}

// writeArtifactsBaseTSTypes — package-local helper to avoid collision with other provider files.
func writeArtifactsBaseTSTypes(t *testing.T, outDir, base string, before, after []*basetypes.Edge, diff EdgeJSONDiff, summary []EdgeKindSummary) {
	t.Helper()

	writeJSONLocalTSTypes(t, outDir, base+"-before.edges.json", before)
	writeJSONLocalTSTypes(t, outDir, base+"-after.edges.json", after)
	writeJSONLocalTSTypes(t, outDir, base+"-added.edges.json", diff.Added)
	writeJSONLocalTSTypes(t, outDir, base+"-removed.edges.json", diff.Removed)
	writeJSONLocalTSTypes(t, outDir, base+"-updated.edges.json", diff.Updated)
	writeJSONLocalTSTypes(t, outDir, base+"-summary.json", summary)

	var removed []map[string]interface{}
	for _, e := range diff.Removed {
		fn := basetypes.ParseUnifiedNodeID(e.From)
		tn := basetypes.ParseUnifiedNodeID(e.To)
		removed = append(removed, map[string]interface{}{
			"from":          e.From,
			"to":            e.To,
			"from_name":     fn.Name,
			"from_file":     fn.FilePath,
			"from_kind":     fn.NodeKind,
			"to_name":       tn.Name,
			"to_file":       tn.FilePath,
			"to_kind":       tn.NodeKind,
			"to_source":     e.Source,
			"kind":          e.Kind,
			"file":          e.SourceFile,
			"line":          e.Line,
			"origin":        e.Origin,
			"confidence":    e.Confidence,
			"is_unresolved": basetypes.IsUnresolvedTarget(e.To),
		})
	}
	writeJSONLocalTSTypes(t, outDir, base+"-removed-detail.json", removed)
}

func writeJSONLocalTSTypes(t *testing.T, dir, name string, data interface{}) {
	t.Helper()
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Logf("MkdirAll %s: %v", dir, err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
		t.Logf("WriteFile %s: %v", name, err)
	}
}
