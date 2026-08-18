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

func TestDataKotlinLSP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := filepath.Join(repoRoot, "testdata", "kotlin")
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	assertLSPProviderReady(t, mgr, "kotlin", absRoot)

	nodes, edges := parseDir(t, repoRoot, "kotlin")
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

	t.Logf("kotlin-language-server: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}

	rdir := filepath.Join(repoRoot, "testdata-parser", "reports", "kotlin", "lsp")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)

	// InterfaceImpl implements VulnRunner
	requireLSPEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/InterfaceImpl.kt", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/VulnRunner.kt", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
}
