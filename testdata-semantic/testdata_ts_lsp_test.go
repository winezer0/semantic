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

func TestDataTsLSP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := filepath.Join(repoRoot, "testdata", "ts")
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	assertLSPProviderReady(t, mgr, "typescript", absRoot)

	nodes, edges := parseDir(t, repoRoot, "ts")
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))

	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	if err != nil {
		t.Logf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Skip("LSP returned no results")
	}

	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("tsserver: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}

	rdir := filepath.Join(repoRoot, "testdata-parser", "reports", "ts", "lsp")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)

	// InterfaceImpl implements VulnRunner
	requireLSPEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/InterfaceImpl.ts", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/VulnRunner.ts", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
}
