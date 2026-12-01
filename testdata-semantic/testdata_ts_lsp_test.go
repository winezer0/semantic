package testsemmgr

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
)

// TestDataTsLSP verifies real cross-file LSP evidence.
func TestDataTsLSP(t *testing.T) {
	if testing.Short() && os.Getenv("TEST_LSP_STRICT") != "1" {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := easyFixtureRoot("ts")
	var logger *slog.Logger
	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })
	assertLSPProviderReady(t, mgr, "typescript", absRoot)
	nodes, edges := parseDir(t, repoRoot, "ts")
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))
	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	requireLSPResults(t, results, err)
	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)
	t.Logf("tsserver: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}
	rdir := filepath.Join(repoRoot, "testdata-semantic-results", "ts", "lsp")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)
	// InterfaceImpl implements VulnRunner
	requireLSPConfirmedEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/InterfaceImpl.ts", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/VulnRunner.ts", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	}, mgr.ProviderForLanguage("typescript").Name())
}
