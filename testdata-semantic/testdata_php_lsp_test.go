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

// TestDataPhpLSP verifies real cross-file LSP evidence.
func TestDataPhpLSP(t *testing.T) {
	if testing.Short() && os.Getenv("TEST_LSP_STRICT") != "1" {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := easyFixtureRoot("php")
	var logger *slog.Logger
	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })
	assertLSPProviderReady(t, mgr, "php", absRoot)
	nodes, edges := parseDir(t, repoRoot, "php")
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))
	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	requireLSPResults(t, results, err)
	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)
	t.Logf("intelephense: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}
	rdir := filepath.Join(repoRoot, "testdata-semantic-results", "php", "lsp")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)
	// InterfaceImpl implements VulnRunner
	requireLSPConfirmedEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/InterfaceImpl.php", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/VulnRunner.php", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	}, mgr.ProviderForLanguage("php").Name())
}
