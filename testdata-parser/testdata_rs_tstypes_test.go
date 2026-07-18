package testsemmgr

import (
    "os"
    "path/filepath"
    "testing"

    "github.com/winezer0/parser/basetypes"
    "github.com/winezer0/parser/memstore"
    "github.com/winezer0/semantic/semmgr"
    "github.com/winezer0/semantic/semtypes"
    "github.com/winezer0/semantic/tstypes"
    "go.uber.org/zap"
)

func TestDataRustTSTypes(t *testing.T) {
    t.Parallel()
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
        ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "rust-types", Enabled: true},
    }, logger)
    if provider == nil || !provider.Available() {
        t.Skip("TSTypes provider rust-types not available")
    }
    mgr.RegisterProvider(provider)

    absRoot := filepath.Join(repoRoot, "testdata", "rust")
    nodes, edges := parseDir(t, repoRoot, "rust")
    g := memstore.NewMemoryStore(nodes, edges)
    before := cloneEdges(g.AllEdges())

    results, err := mgr.EnrichAll(g, map[string]string{"": absRoot})
    if err != nil { t.Logf("EnrichAll: %v", err) }
    if len(results) == 0 { t.Skip("TSTypes no results for rust") }

    after := cloneEdges(g.AllEdges())
    diff := calcDiff(before, after)
    summary := summarizeDiff(diff)

    rdir := filepath.Join(repoRoot, "testdata-parser", "reports", "rust", "tstypes")
    os.MkdirAll(rdir, 0755)
    writeJSON(t, rdir, "summary.json", summary)
    t.Logf("[rust/tstypes] added=%d removed=%d upgraded=%d",
        len(diff.Added), len(diff.Removed), len(diff.Updated))

    // InterfaceImpl implements VulnRunner trait
    assertEdge(t, g, edgeMatch{
        FromName: "InterfaceImpl", FromFile: "cmd_exec/interface_impl.rs", FromKind: basetypes.KindType,
        ToName: "VulnRunner", ToFile: "iface/vuln_runner.rs", ToKind: basetypes.KindInterface,
        Kind: basetypes.EdgeImplements,
    })
}
