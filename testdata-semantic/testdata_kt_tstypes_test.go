package testsemmgr

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
	"github.com/winezer0/semantic/tstypes"
	"go.uber.org/zap"
)

func TestDataKotlinTSTypes(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	repoRoot := repoRootDir(t)
	logger := zap.NewNop()

	cfg := semtypes.Config{Enabled: true, TSTypes: tstypes.DefaultConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	provider := tstypes.NewProviderFromConfig(&semtypes.TSTypesProviderConfig{
		ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "kotlin-types", Enabled: true},
	}, logger)
	if provider == nil || !provider.Available() {
		t.Skip("TSTypes provider kotlin-types not available")
	}
	mgr.RegisterProvider(provider)

	absRoot := filepath.Join(repoRoot, "testdata", "kotlin")
	nodes, edges := parseDir(t, repoRoot, "kotlin")
	g := memstore.NewMemoryStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))

	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	if err != nil {
		t.Logf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Skip("TSTypes no results for kotlin")
	}

	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	rdir := filepath.Join(repoRoot, "testdata-parser", "reports", "kotlin", "tstypes")
	os.MkdirAll(rdir, 0755)
	writeJSON(t, rdir, "summary.json", summary)
	t.Logf("[kotlin/tstypes] added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))

	// InterfaceImpl implements VulnRunner
	assertEdge(t, g, edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/InterfaceImpl.kt", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/VulnRunner.kt", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	})
}
