package testsemmgr

import (
	"context"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDataRustLSP(t *testing.T) {
	if testing.Short() && os.Getenv("TEST_LSP_STRICT") != "1" {
		t.Skip("skipping integration test in short mode")
	}
	skipUnlessLSPEnabled(t)
	repoRoot := repoRootDir(t)
	absRoot := easyFixtureRoot("rust")
	lockPath := filepath.Join(absRoot, "Cargo.lock")
	if _, err := os.Stat(lockPath); os.IsNotExist(err) {
		t.Cleanup(func() {
			if err := os.Remove(lockPath); err != nil && !os.IsNotExist(err) {
				t.Errorf("remove generated Cargo lock: %v", err)
			}
		})
	}
	var logger *slog.Logger
	cfg := semtypes.Config{Enabled: true, LSP: lspprovider.DefaultLSPConfigs()}
	mgr := semmgr.NewManager(cfg, logger)
	mgr.RegisterBuiltinProviders()
	t.Cleanup(func() { mgr.Close() })
	assertLSPProviderReady(t, mgr, "rust", absRoot)
	nodes, edges := parseDir(t, repoRoot, "rust")
	g := memstore.NewMemoryStore(nodes, edges)
	for _, edge := range edges {
		if edge.Kind == basetypes.EdgeImplements {
			t.Logf("parser implementation: %+v", edge)
		}
	}
	p := mgr.ProviderForLanguage("rust").(*lspprovider.Provider)
	for _, edge := range edges {
		if edge.Kind != basetypes.EdgeImplements {
			continue
		}
		column := rustIdentifierColumn(t, absRoot, edge.SourceFile, edge.Line, basetypes.UnresolvedName(edge.To))
		definitions, err := p.Definition(absRoot, edge.SourceFile, basetypes.ZeroBasedLineFromSourceLine(edge.Line), column)
		t.Logf("implementation target definitions: %+v error=%v", definitions, err)
	}
	for _, node := range nodes {
		if node.Kind != basetypes.KindInterface || node.Name != "VulnRunner" {
			continue
		}
		column := rustIdentifierColumn(t, absRoot, node.FilePath, node.StartLine, node.Name)
		locations, err := p.FindImplementations(absRoot, node.FilePath, basetypes.ZeroBasedLineFromSourceLine(node.StartLine), column)
		t.Logf("implementation locations: %+v error=%v", locations, err)
		items, err := p.PrepareTypeHierarchy(absRoot, node.FilePath, basetypes.ZeroBasedLineFromSourceLine(node.StartLine), column)
		t.Logf("type hierarchy: %+v error=%v", items, err)
		for _, item := range items {
			subs, err := p.Subtypes(absRoot, item)
			t.Logf("subtypes: %+v error=%v", subs, err)
		}
	}
	before := cloneEdges(testgraph.AllEdges(context.Background(), g))
	results, err := mgr.EnrichAll(context.Background(), g, map[string]string{"": absRoot})
	if err != nil {
		t.Fatalf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("LSP returned no results")
	}
	after := cloneEdges(testgraph.AllEdges(context.Background(), g))
	diff := calcDiff(before, after)
	summary := summarizeDiff(diff)
	t.Logf("rust-analyzer: added=%d removed=%d upgraded=%d",
		len(diff.Added), len(diff.Removed), len(diff.Updated))
	for _, s := range summary {
		t.Logf("  kind=%s added=%d removed=%d upgraded=%d", s.Kind, s.Added, s.Removed, s.Updated)
	}
	// InterfaceImpl implements VulnRunner trait
	match := edgeMatch{
		FromName: "InterfaceImpl", FromFile: "cmd_exec/interface_impl.rs", FromKind: basetypes.KindType,
		ToName: "VulnRunner", ToFile: "iface/vuln_runner.rs", ToKind: basetypes.KindInterface,
		Kind: basetypes.EdgeImplements,
	}
	edge, err := findEdge(g, match)
	if err != nil || edge == nil {
		t.Fatalf("missing Rust implementation edge: edge=%+v error=%v", edge, err)
	}
	t.Logf("resolved implementation: %+v", edge)
	if edge.Origin != basetypes.OriginLSPResolved || basetypes.IsUnresolvedTarget(edge.To) {
		t.Fatalf("Rust implementation was not resolved by LSP: %+v", edge)
	}
	if edge.SourceFile != match.FromFile || edge.Line != 8 || edge.Meta[basetypes.MetaSemanticSource] != "rust-analyzer" {
		t.Fatalf("Rust implementation lost occurrence or provider evidence: %+v", edge)
	}
	occurrences := 0
	for _, candidate := range after {
		if candidate.Kind == basetypes.EdgeImplements && candidate.From == edge.From && candidate.SourceFile == edge.SourceFile && candidate.Line == edge.Line {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatalf("expected one implementation occurrence after replacement, got %d", occurrences)
	}
}

// rustIdentifierColumn reads the fixture before the provider has opened its documents.
func rustIdentifierColumn(t *testing.T, root, path string, line int, name string) int {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("read Rust fixture: %v", err)
	}
	lines := strings.Split(string(source), "\n")
	if line <= 0 || line > len(lines) {
		t.Fatalf("invalid Rust fixture line: %s:%d", path, line)
	}
	column := strings.Index(lines[line-1], name)
	if column < 0 {
		t.Fatalf("Rust identifier %s absent at %s:%d", name, path, line)
	}
	return column + basetypes.SourceColumnBase
}
