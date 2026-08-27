package testsemmgr

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/winezer0/semantic/testgraph"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

func TestDataGoAnalysis(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	repoRoot := repoRootDir(t)
	logger := zap.NewNop()

	// GoAnalysis requires a go module context. Create a temp dir, init module, and copy the fixture.
	tmp, err := os.MkdirTemp("", "analysis-go-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	// srcDir holds both the Go source files and go.mod so that goanalysis'
	// package loader can discover them. parseDir needs the conventional
	// <root>/testdata/<lang> layout, so mirror the files into tmp/testdata/go/.
	modDir := filepath.Join(tmp, "mod")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}

	initCmd := exec.Command("go", "mod", "init", "example.com/t2")
	initCmd.Dir = modDir
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Skipf("go mod init failed: %s", out)
	}

	copyTestdata(t, easyFixtureRoot("go"), modDir)

	cfg := semtypes.Config{Enabled: true}
	cfg.GoAnalysis = goanalysis.DefaultConfigs()

	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	// Confirm goanalysis provider is registered and available
	if mgr.GoAnalysisProvider() == nil {
		t.Skip("goanalysis provider not registered")
	}
	hasGoAnalysis := false
	for _, p := range mgr.AllProviders() {
		if p.Available() {
			hasGoAnalysis = true
			break
		}
	}
	if !hasGoAnalysis {
		t.Skip("no GoAnalysis provider available")
	}

	// Parse from the canonical testdata dir (matches langDir="go")
	filesDir := filepath.Join(tmp, "testdata", "go")
	if err := os.MkdirAll(filesDir, 0755); err != nil {
		t.Fatal(err)
	}
	copyTestdata(t, easyFixtureRoot("go"), filesDir)
	nodes, edges := parseDir(t, tmp, "go")
	t.Logf("Parsed: %d nodes, %d edges", len(nodes), len(edges))
	g := newStore(nodes, edges)
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))

	// Pass the module-rooted dir to goanalysis so go/packages finds go.mod
	results, rerr := mgr.EnrichAll(context.Background(), g, map[string]string{"": modDir})
	if rerr != nil {
		t.Logf("EnrichAll err: %v", rerr)
	}
	if len(results) == 0 {
		t.Skip("goanalysis: no enrichment results")
	}

	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("[go/analysis] added=%d removed=%d updated=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d updated=%d",
			s.Kind, s.Added, s.Removed, s.Updated)
	}

	outDir := filepath.Join(repoRoot, "testdata-parser", "reports", "go", "analysis")
	writeArtifactsBaseGoAnalysis(t, outDir, "go-analysis", before, after, diff, summary)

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

	// === Issue 1+3 verification: chained external symbols correctly resolve to NODE:: prefix ===
	assertExternalSymbolEdge(t, g, "execHandler", "main.go", string(basetypes.EdgeCalls),
		"net/url", "Values", "Get", "NODE")
	assertExternalSymbolEdge(t, g, "execHandler", "main.go", string(basetypes.EdgeCalls),
		"net/url", "URL", "Query", "NODE")
	assertExternalSymbolEdge(t, g, "execHandler", "main.go", string(basetypes.EdgeCalls),
		"net/http", "ResponseWriter", "Write", "NODE")
	assertExternalSymbolEdge(t, g, "main", "main.go", string(basetypes.EdgeCalls),
		"net/http", "", "HandleFunc", "NODE")
	assertExternalSymbolEdge(t, g, "main", "main.go", string(basetypes.EdgeCalls),
		"net/http", "", "ListenAndServe", "NODE")
	// Non-chained external symbols.
	assertExternalSymbolEdge(t, g, "Exec", "common/vuln_parent.go", string(basetypes.EdgeCalls),
		"os/exec", "", "Command", "NODE")
	assertExternalSymbolEdge(t, g, "Exec", "common/vuln_parent.go", string(basetypes.EdgeCalls),
		"os/exec", "Cmd", "CombinedOutput", "NODE")
	// Type references should also have NODE:: prefix.
	assertExternalSymbolEdge(t, g, "execHandler", "main.go", string(basetypes.EdgeReferences),
		"net/http", "", "ResponseWriter", "NODE")
}

// writeArtifactsBaseGoAnalysis — package-local helper to avoid collision with other provider files.
func writeArtifactsBaseGoAnalysis(t *testing.T, outDir, base string, before, after []*basetypes.Edge, diff EdgeJSONDiff, summary []EdgeKindSummary) {
	t.Helper()

	writeJSONLocalAnalysis(t, outDir, base+"-before.edges.json", before)
	writeJSONLocalAnalysis(t, outDir, base+"-after.edges.json", after)
	writeJSONLocalAnalysis(t, outDir, base+"-added.edges.json", diff.Added)
	writeJSONLocalAnalysis(t, outDir, base+"-removed.edges.json", diff.Removed)
	writeJSONLocalAnalysis(t, outDir, base+"-updated.edges.json", diff.Updated)
	writeJSONLocalAnalysis(t, outDir, base+"-summary.json", summary)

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
	writeJSONLocalAnalysis(t, outDir, base+"-removed-detail.json", removed)
}

func writeJSONLocalAnalysis(t *testing.T, dir, name string, data interface{}) {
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
