package testsemmgr

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

func TestDataCppLSP(t *testing.T) {
	repoRoot := repoRootDir(t)
	absRoot := filepath.Join(repoRoot, "testdata", "cpp")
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

	nodes, edges := parseDir(t, repoRoot, "cpp")
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
	if err != nil {
		t.Logf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Skip("LSP returned no results")
	}

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("clangd: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}

	rdir := filepath.Join(repoRoot, "testdata-parser", "reports", "cpp", "lsp")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)
}
