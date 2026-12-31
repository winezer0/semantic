package tstypes

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/pathmatch"
	"github.com/winezer0/semantic/testgraph"
)

// buildFixture writes the fixture files under a temp dir, indexes them
// with the real per-language extractors (so the graph carries the
// exact node-ID and unresolved-edge conventions the daemon's index
// produces), and returns the graph plus the repo root.
func buildFixture(t *testing.T, files map[string]string) (*graph_memory.MemoryStore, string) {
	t.Helper()
	dir := t.TempDir()
	g := graph_memory.New()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()
	for rel, content := range files {
		abs := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		lang, ok := reg.DetectLanguage(rel)
		if !ok {
			t.Fatalf("no language for %s", rel)
		}
		ext, ok := reg.GetByLanguage(lang)
		if !ok {
			t.Fatalf("no extractor for %s", lang)
		}
		res, err := ext.Extract(rel, []byte(content), nil)
		if err != nil {
			t.Fatalf("extract %s: %v", rel, err)
		}
		if res.Tree != nil {
			res.Tree.Close()
		}
		g.AddBatch(res.Nodes, res.Edges)
	}
	return g, dir
}

// nodeByNameKind returns the unique node with the given name and kind.
func nodeByNameKind(t *testing.T, g *graph_memory.MemoryStore, name string, kind basetypes.NodeKind) *basetypes.Node {
	t.Helper()
	var found *basetypes.Node
	for _, n := range testgraph.NodesByName(context.Background(), g, name) {
		if n.Kind != kind {
			continue
		}
		if found != nil {
			t.Fatalf("multiple %s nodes named %q", kind, name)
		}
		found = n
	}
	if found == nil {
		t.Fatalf("no %s node named %q", kind, name)
	}
	return found
}

// callEdgeTo returns the first calls-edge from the caller whose target
// id is exactly to.
func callEdgeTo(g *graph_memory.MemoryStore, fromID, to string) *basetypes.Edge {
	for _, e := range testgraph.OutEdges(context.Background(), g, fromID) {
		if e.Kind == basetypes.EdgeCalls && e.To == to {
			return e
		}
	}
	return nil
}

// callEdgesNamed returns every calls-edge from the caller whose target
// trailing name matches.
func callEdgesNamed(g *graph_memory.MemoryStore, fromID, name string) []*basetypes.Edge {
	var out []*basetypes.Edge
	ctx := context.Background()
	for _, e := range testgraph.OutEdges(ctx, g, fromID) {
		if e.Kind != basetypes.EdgeCalls {
			continue
		}
		info := pathmatch.NodeInfoFromEdgeTarget(e)
		if !e.HasUnresolvedTarget() {
			info = pathmatch.MergeNodeInfo(info, pathmatch.NodeInfoFromNode(testgraph.Node(ctx, g, e.To)))
		}
		if name != "" && info.TrailingName() == name {
			out = append(out, e)
		}
	}
	return out
}

// edgeBetween returns the edge of the given kind between two node ids.
func edgeBetween(g *graph_memory.MemoryStore, fromID string, kind basetypes.EdgeKind, toID string) *basetypes.Edge {
	for _, e := range testgraph.OutEdges(context.Background(), g, fromID) {
		if e.Kind == kind && e.To == toID {
			return e
		}
	}
	return nil
}

// assertASTProvenance checks the edge carries this engine's stamp.
func assertASTProvenance(t *testing.T, e *basetypes.Edge, provider string) {
	t.Helper()
	if e.Origin != basetypes.OriginASTResolved {
		t.Errorf("origin = %q, want %q", e.Origin, basetypes.OriginASTResolved)
	}
	if e.Meta == nil || e.Meta[basetypes.MetaSemanticSource] != provider {
		t.Errorf("semantic_source = %v, want %q", e.Meta[basetypes.MetaSemanticSource], provider)
	}
	if basetypes.OriginScore(e.Origin) < basetypes.OriginScore(basetypes.OriginASTResolved) {
		t.Errorf("origin score = %v, want AST-resolved score", basetypes.OriginScore(e.Origin))
	}
}

// assertUntouched checks no engine stamp landed on any calls-edge of
// the caller matching the method name — the negative-case contract.
func assertUntouched(t *testing.T, g *graph_memory.MemoryStore, fromID, method, provider string) {
	t.Helper()
	for _, e := range callEdgesNamed(g, fromID, method) {
		if e.Meta != nil && e.Meta[basetypes.MetaSemanticSource] == provider {
			t.Errorf("edge %s -> %s was touched by %s; want untouched", e.From, e.To, provider)
		}
		if !basetypes.IsUnresolvedTarget(e.To) && !strings.Contains(e.To, "::") {
			t.Errorf("edge target %q unexpectedly resolved", e.To)
		}
	}
}
