package testsemmgr

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

func TestDataGoSCIP(t *testing.T) {
	repoRoot := repoRootDir(t)
	logger := zap.NewNop()

	// Create a temp dir to host a self-contained Go module tree for SCIP
	// indexing. SCIP (scip-go) runs from the module root; the Go files are
	// placed in a subtree that mirrors the original testdata/go/ layout.
	tmp, err := os.MkdirTemp("", "scip-go-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)

	// Build a self-contained Go module inside modDir so scip-go finds go.mod.
	// parseDir needs the canonical <root>/testdata/<langName> layout, so we
	// *also* mirror the source into tmp/testdata/go/ and parse from there.
	// SCIP's document RelativePaths will use modDir's relative layout, which
	// mirrors the testdata/go/ layout exactly — the edge assertions at the
	// bottom of the test therefore match.
	modDir := filepath.Join(tmp, "mod")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Initialise a Go module at modDir
	initCmd := exec.Command("go", "mod", "init", "example.com/t")
	initCmd.Dir = modDir
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Skipf("go mod init failed: %s", out)
	}

	copyTestdata(t, filepath.Join(repoRoot, "testdata", "go"), modDir)

	cfg := semtypes.Config{Enabled: true}
	cfg.SCIP = []semtypes.SCIPProviderConfig{
		{
			ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-go", Enabled: true},
			Command:             "scip-go",
			Languages:           []string{"go"},
		},
	}

	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	// Confirm scip-go is available on PATH
	hasSCIP := false
	for _, p := range mgr.AllProviders() {
		if p.Name() == "scip-go" && p.Available() {
			hasSCIP = true
			break
		}
	}
	if !hasSCIP {
		t.Skip("scip-go provider not available")
	}

	// Parse from the canonical testdata dir (matches langDir="go")
	filesDir := filepath.Join(tmp, "testdata", "go")
	if err := os.MkdirAll(filesDir, 0755); err != nil {
		t.Fatal(err)
	}
	copyTestdata(t, filepath.Join(repoRoot, "testdata", "go"), filesDir)
	nodes, edges := parseDir(t, tmp, "go")
	t.Logf("Parsed: %d nodes, %d edges", len(nodes), len(edges))
	g := newStore(nodes, edges)
	before := cloneEdges(g.AllEdges())

	// SCIP runs from modDir (where go.mod is)
	results, rerr := mgr.EnrichAll(g, map[string]string{"": modDir})
	if rerr != nil {
		t.Logf("EnrichAll err: %v", rerr)
	}
	if len(results) == 0 {
		t.Skip("scip-go: no enrichment results")
	}

	after := cloneEdges(g.AllEdges())
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)

	t.Logf("[go/scip] added=%d removed=%d updated=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d updated=%d",
			s.Kind, s.Added, s.Removed, s.Updated)
	}

	outDir := filepath.Join(repoRoot, "testdata-parser", "reports", "go", "scip")
	writeArtifactsBase(t, outDir, "go-scip", before, after, diff, summary)

	// SCIP reliably identifies these relationships:
	//   - InterfaceImpl.Run() calls VulnParent.Exec()  (EdgeCalls)
	//   - InterfaceImpl references VulnRunner (the interface it implements) (EdgeReferences)
	// SCIP produces method-level call edges: InterfaceImpl.Run() calls VulnParent.Exec()
	// InterfaceImpl.Run() is parsed as a method by tree-sitter/SCIP
	assertEdge(t, g, edgeMatch{
		FromName: "Run", FromFile: "cmd_exec/interface_impl.go", FromKind: basetypes.KindMethod,
		ToName:   "Exec", ToFile: "common/vuln_parent.go", ToKind: basetypes.KindMethod,
		Kind:     basetypes.EdgeCalls,
	})
}

// writeArtifactsBase writes all provider artifacts keyed by base name.
func writeArtifactsBase(t *testing.T, outDir, base string, before, after []*basetypes.Edge, diff EdgeJSONDiff, summary []EdgeKindSummary) {
	t.Helper()

	writeJSONLocal(t, outDir, base+"-before.edges.json", before)
	writeJSONLocal(t, outDir, base+"-after.edges.json", after)
	writeJSONLocal(t, outDir, base+"-added.edges.json", diff.Added)
	writeJSONLocal(t, outDir, base+"-removed.edges.json", diff.Removed)
	writeJSONLocal(t, outDir, base+"-updated.edges.json", diff.Updated)
	writeJSONLocal(t, outDir, base+"-summary.json", summary)

	var removed []map[string]interface{}
	for _, e := range diff.Removed {
		fn := basetypes.ParseUnifiedNodeID(e.From)
		tn := basetypes.ParseUnifiedNodeID(e.To)
		removed = append(removed, map[string]interface{}{
			"from":          e.From,
			"to":            e.To,
			"from_name":     fn.Name,
			"from_file":     fn.FilePath,
			"from_kind":     fn.NodeKind,
			"to_name":       tn.Name,
			"to_file":       tn.FilePath,
			"to_kind":       tn.NodeKind,
			"to_source":     tn.Source,
			"kind":          e.Kind,
			"file":          e.SourceFile,
			"line":          e.Line,
			"origin":        e.Origin,
			"confidence":    e.Confidence,
			"is_unresolved": basetypes.IsUnresolvedTarget(e.To),
		})
	}
	writeJSONLocal(t, outDir, base+"-removed-detail.json", removed)
}

// writeJSONLocal writes data as indented JSON (local alias to avoid collision with writeJSON in package).
func writeJSONLocal(t *testing.T, dir, name string, data interface{}) {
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
