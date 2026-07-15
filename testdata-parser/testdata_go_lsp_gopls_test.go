package testsemmgr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

func TestDataGoLSP(t *testing.T) {
	repoRoot := repoRootDir(t)
	absRoot := filepath.Join(repoRoot, "testdata", "go")
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	hasLSP := false
	for _, p := range mgr.AllProviders() {
		if p.Available() {
			hasLSP = true
			break
		}
	}
	if !hasLSP {
		t.Skip("no LSP provider available")
	}

	nodes, edges := parseDir(t, repoRoot, "go")
	t.Logf("Parsed: %d nodes, %d edges", len(nodes), len(edges))
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
	if err != nil {
		t.Fatalf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Skip("LSP returned no results")
	}

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("gopls: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}

	// 输出详细边信息
	outDir := filepath.Join(repoRoot, "testdata-parser", "reports-gopls")
	os.MkdirAll(outDir, 0755)
	writeArtifacts(t, outDir, before, after, diff, summary)

	// ID-format-agnostic 断言
	assertEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/interface_impl.go", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/vuln_runner.go", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
	assertEdge(t, g, edgeMatch{
		FromName: "VulnChild", FromFile: "common/vuln_child.go", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/vuln_runner.go", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
}

func writeArtifacts(t *testing.T, outDir string, before, after []*basetypes.Edge, diff EdgeJSONDiff, summary []EdgeKindSummary) {
	writeJSON(t, outDir, "testdata-go-gopls-before.edges.json", before)
	writeJSON(t, outDir, "testdata-go-gopls-after.edges.json", after)
	writeJSON(t, outDir, "testdata-go-gopls-added.edges.json", diff.Added)
	writeJSON(t, outDir, "testdata-go-gopls-removed.edges.json", diff.Removed)
	writeJSON(t, outDir, "testdata-go-gopls-upgraded.edges.json", diff.Updated)
	writeJSON(t, outDir, "testdata-go-gopls-summary.json", summary)

	// 输出 removed edges 详情
	var removed []map[string]interface{}
	for _, e := range diff.Removed {
		fn := basetypes.ParseUnifiedNodeID(e.From)
		tn := basetypes.ParseUnifiedNodeID(e.To)
		removed = append(removed, map[string]interface{}{
			"from":        e.From,
			"to":          e.To,
			"from_name":   fn.Name,
			"from_file":   fn.FilePath,
			"from_kind":   fn.NodeKind,
			"to_name":     tn.Name,
			"to_file":     tn.FilePath,
			"to_kind":     tn.NodeKind,
			"to_source":   tn.Source,
			"kind":        e.Kind,
			"file":        e.SourceFile,
			"line":        e.Line,
			"origin":      e.Origin,
			"confidence":  e.Confidence,
			"is_unresolved": basetypes.IsUnresolvedTarget(e.To),
		})
	}
	writeJSON(t, outDir, "testdata-go-gopls-removed-detail.json", removed)
}

func writeJSON(t *testing.T, dir, name string, data interface{}) {
	t.Helper()
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(filepath.Join(dir, name), raw, 0644)
}