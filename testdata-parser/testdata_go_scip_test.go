package testsemmgr

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// TestDataGoSCIP tests scip-go using testdata/go.
// Test data is copied to a temp directory (original already has go.mod) to preserve module structure.
func TestDataGoSCIP(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}
	tmpDir, err := os.MkdirTemp("", "scip-go-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	srcDir := filepath.Join("..", "testdata", "go")
	copyDirContents(t, srcDir, tmpDir)

	nodes, edges := parseDir(t, "..", "go")
	g := newStore(nodes, edges)

	logger := zap.NewNop()
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{
				ProviderConfigEntry: semtypes.ProviderConfigEntry{
					Name: "scip-go", Priority: 1, Enabled: true,
				},
				Command:   "scip-go",
				Languages: []string{"go"},
			},
		},
	}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })

	results, enrichErr := mgr.EnrichAll(context.Background(), g, map[string]string{"": tmpDir})
	if enrichErr != nil {
		t.Logf("EnrichAll error: %v", enrichErr)
	}
	if len(results) == 0 {
		t.Skip("scip-go returned no results")
	}

	// Copy SCIP index to output directory for analysis.
	outputDir := filepath.Join("..", "reports", "go", "scip")
	os.MkdirAll(outputDir, 0755)
	indexSrc := filepath.Join(tmpDir, "index.scip")
	if _, serr := os.Stat(indexSrc); serr == nil {
		data, rerr := os.ReadFile(indexSrc)
		if rerr == nil {
			os.WriteFile(filepath.Join(outputDir, "scip-index.scip"), data, 0644)
			t.Logf("SCIP index saved to: %s", filepath.Join(outputDir, "scip-index.scip"))
		}
	}

	// Output statistics.
	t.Logf("=== Go SCIP ===")
	for _, r := range results {
		t.Logf("  provider=%s confirmed=%d added=%d refuted=%d enriched=%d coverage=%.1f%%",
			r.Provider, r.EdgesConfirmed, r.EdgesAdded, r.EdgesRefuted, r.NodesEnriched, r.CoveragePercent)
	}

	// Print added/confirmed edges.
	t.Logf(" === Added/Confirmed edges ===")

	// Count edges by kind.
	edgeKinds := make(map[basetypes.EdgeKind]int)
	for _, e := range memstore.MustReadAllEdges(context.Background(), g) {
		edgeKinds[e.Kind]++
	}
	for kind, count := range edgeKinds {
		t.Logf("  kind=%s count=%d", kind, count)
	}

	t.Logf("  total nodes: %d, total edges: %d", len(memstore.MustReadAllNodes(context.Background(), g)), len(memstore.MustReadAllEdges(context.Background(), g)))
}

func copyDirContents(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("read dir %s: %v", src, err)
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			os.MkdirAll(dstPath, 0755)
			copyDirContents(t, srcPath, dstPath)
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("read %s: %v", srcPath, err)
		}
		if err := os.WriteFile(dstPath, data, 0644); err != nil {
			t.Fatalf("write %s: %v", dstPath, err)
		}
	}
}
