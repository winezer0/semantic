package testsemmgr

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
	"go.uber.org/zap"
)

func TestDataGoLSP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := easyFixtureRoot("go")
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	assertLSPProviderReady(t, mgr, "go", absRoot)

	nodes, edges := parseDir(t, repoRoot, "go")
	t.Logf("Parsed: %d nodes, %d edges", len(nodes), len(edges))
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))

	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	if err != nil {
		t.Fatalf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Skip("LSP returned no results")
	}

	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	// Print SemanticUpgrades.
	for _, r := range results {
		t.Logf("PROVIDER: %s semantic_upgrades=%d confirmed=%d added=%d",
			r.Provider, r.SemanticUpgrades, r.EdgesConfirmed, r.EdgesAdded)
	}

	t.Logf("gopls: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))

	// Output detailed edge info.
	outDir := filepath.Join(repoRoot, "testdata-parser", "reports", "go", "lsp")
	os.MkdirAll(outDir, 0755)
	writeArtifacts(t, outDir, before, after, diff, summary)

	// ID-format-agnostic assertions.
	requireLSPEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/interface_impl.go", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/vuln_runner.go", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
	requireLSPEdge(t, g, edgeMatch{
		FromName: "VulnChild", FromFile: "common/vuln_child.go", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/vuln_runner.go", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
}

func writeArtifacts(t *testing.T, outDir string, before, after []*basetypes.Edge, diff EdgeJSONDiff, summary []EdgeKindSummary) {
	writeJSON(t, outDir, "go-lsp-before.edges.json", before)
	writeJSON(t, outDir, "go-lsp-after.edges.json", after)
	writeJSON(t, outDir, "go-lsp-added.edges.json", diff.Added)
	writeJSON(t, outDir, "go-lsp-removed.edges.json", diff.Removed)
	writeJSON(t, outDir, "go-lsp-upgraded.edges.json", diff.Updated)
	writeJSON(t, outDir, "go-lsp-summary.json", summary)

	// Output removed edges details.
	var removed []map[string]interface{}
	for _, e := range diff.Removed {
		fn := basetypes.ParseUnifiedNodeID(e.From)
		tn := basetypes.ParseUnifiedNodeID(e.To)
		removed = append(removed, map[string]interface{}{
			"from":                e.From,
			"to":                  e.To,
			"from_name":           fn.Name,
			"from_file":           fn.FilePath,
			"from_kind":           fn.NodeKind,
			"to_name":             tn.Name,
			"to_file":             tn.FilePath,
			"to_kind":             tn.NodeKind,
			"target_module_class": e.TargetModuleClass,
			"resolution_state":    e.ResolutionState,
			"kind":                e.Kind,
			"file":                e.SourceFile,
			"line":                e.Line,
			"origin":              e.Origin,
			"confidence":          basetypes.OriginScore(e.Origin),
			"is_unresolved":       basetypes.IsUnresolvedTarget(e.To),
		})
	}
	writeJSON(t, outDir, "go-lsp-removed-detail.json", removed)
}
