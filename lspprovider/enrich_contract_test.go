package lspprovider

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// providerGraph supplies isolated graph data against the shared source fixture.
func providerGraph(t *testing.T) (string, *graph_memory.MemoryStore, []*basetypes.Node) {
	t.Helper()
	root, err := filepath.Abs("../../vulndemo/others/lsp-provider")
	require.NoError(t, err)
	g := graph_memory.New()
	nodes := []*basetypes.Node{
		{Kind: basetypes.KindFunction, Name: "Caller", StartLine: 5, EndLine: 8},
		{Kind: basetypes.KindFunction, Name: "Target", StartLine: 11, EndLine: 11},
		{Kind: basetypes.KindInterface, Name: "Contract", StartLine: 14, EndLine: 14},
		{Kind: basetypes.KindType, Name: "Concrete", StartLine: 17, EndLine: 17},
		{Kind: basetypes.KindVariable, Name: "Value", StartLine: 23, EndLine: 23},
	}
	for _, node := range nodes {
		node.FilePath, node.Language = "sample.go", "go"
		node.ID = lspTestNodeID(node.Kind, node.Name, node.FilePath, node.Language)
		g.AddNode(node)
	}
	return root, g, nodes
}

// nodeLocation preserves the fixture's public one-based declaration coordinates.
func nodeLocation(root string, node *basetypes.Node) lspclient.Location {
	return lspclient.Location{URI: pathToURI(filepath.Join(root, node.FilePath)), Range: lspclient.Range{Start: lspclient.Position{Line: node.StartLine - 1}, End: lspclient.Position{Line: node.StartLine - 1}}}
}

// TestHierarchyEdges preserves exact occurrences, direction and duplicate-free persistence.
func TestHierarchyEdges(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "add", true: "confirm"}[existing], func(t *testing.T) {
			root, g, nodes := providerGraph(t)
			p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
			locator, err := newNodeLocator(t.Context(), g, p.languages)
			require.NoError(t, err)
			if existing {
				g.AddEdge(&basetypes.Edge{From: nodes[0].ID, To: nodes[1].ID, Kind: basetypes.EdgeCalls, SourceFile: "sample.go", Line: 6, SourceCol: 2, Origin: basetypes.OriginASTResolved})
				g.AddEdge(&basetypes.Edge{From: nodes[3].ID, To: nodes[2].ID, Kind: basetypes.EdgeImplements, SourceFile: "sample.go", Line: 17, Origin: basetypes.OriginASTResolved})
			}
			result := &semtypes.EnrichResult{}
			location := nodeLocation(root, nodes[1])
			item := lspclient.CallHierarchyItem{Name: "Target", URI: location.URI, SelectionRange: location.Range}
			ranges := []lspclient.Range{{Start: lspclient.Position{Line: 5, Character: 1}, End: lspclient.Position{Line: 5, Character: 7}}}
			require.NoError(t, p.recordHierarchyCall(t.Context(), g, root, locator, nodes[0], item, ranges, true, result))
			require.NoError(t, p.applyImplementationLocations(t.Context(), g, root, locator, nodes[2], []lspclient.Location{nodeLocation(root, nodes[3])}, result))
			before := *result
			require.NoError(t, p.recordHierarchyCall(t.Context(), g, root, locator, nodes[0], item, ranges, true, result))
			require.NoError(t, p.applyImplementationLocations(t.Context(), g, root, locator, nodes[2], []lspclient.Location{nodeLocation(root, nodes[3])}, result))
			require.Equal(t, before.EdgesAdded, result.EdgesAdded)
			edges, err := g.AllEdgesContext(t.Context())
			require.NoError(t, err)
			require.Len(t, edges, 2)
			for _, edge := range edges {
				require.Equal(t, "sample.go", edge.SourceFile)
				require.NotEmpty(t, edge.Origin)
			}
			if existing {
				require.Equal(t, 2, before.EdgesConfirmed)
			} else {
				require.Equal(t, 2, result.EdgesAdded)
			}
		})
	}
}

// TestTypeRelations exercises supertype/subtype direction and repeat confirmation.
func TestTypeRelations(t *testing.T) {
	for _, super := range []bool{false, true} {
		root, g, nodes := providerGraph(t)
		p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
		locator, err := newNodeLocator(t.Context(), g, nil)
		require.NoError(t, err)
		cur, other := nodes[3], nodes[2]
		if !super {
			cur, other = other, cur
		}
		location := nodeLocation(root, other)
		item := lspclient.TypeHierarchyItem{Name: other.Name, URI: location.URI, SelectionRange: location.Range}
		result := &semtypes.EnrichResult{}
		require.NoError(t, p.linkTypeHierarchy(t.Context(), g, root, locator, cur, item, super, result))
		require.Equal(t, 1, result.EdgesAdded)
		require.NoError(t, p.linkTypeHierarchy(t.Context(), g, root, locator, cur, item, super, result))
		edges, err := g.AllEdgesContext(t.Context())
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, nodes[3].ID, edges[0].From)
		require.Equal(t, nodes[2].ID, edges[0].To)
	}
}

// TestDefinitionFallbacks replaces each unresolved call without dropping its source location.
func TestDefinitionFallbacks(t *testing.T) {
	for _, callsOnly := range []bool{false, true} {
		root, g, nodes := providerGraph(t)
		server := newFakeLSPServer()
		server.handle("textDocument/definition", func(json.RawMessage) (any, *lspclient.JSONRPCError) {
			return []lspclient.Location{nodeLocation(root, nodes[1])}, nil
		})
		p, cleanup := providerWithFakeServer(t, server, []string{"go"})
		defer cleanup()
		stub := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Target", Language: "go"}.ToNodeID()
		g.AddEdge(&basetypes.Edge{From: nodes[0].ID, To: stub, Kind: basetypes.EdgeCalls, SourceFile: "sample.go", Line: 6, SourceCol: 2, Origin: basetypes.OriginASTResolved})
		locator, err := newNodeLocator(t.Context(), g, p.languages)
		require.NoError(t, err)
		result := &semtypes.EnrichResult{}
		if callsOnly {
			err = p.enrichPhaseCallDefFallback(t.Context(), g, locator, root, result)
		} else {
			err = p.enrichPhaseDefinitionFallback(t.Context(), g, locator, root, result)
		}
		require.NoError(t, err)
		edges, err := g.AllEdgesContext(t.Context())
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, nodes[1].ID, edges[0].To)
		require.Equal(t, 6, edges[0].Line)
		require.Equal(t, 2, edges[0].SourceCol)
	}
}

// TestReferenceLocations confirms the input occurrence and records independent reference sites.
func TestReferenceLocations(t *testing.T) {
	root, g, nodes := providerGraph(t)
	p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	locator, err := newNodeLocator(t.Context(), g, nil)
	require.NoError(t, err)
	edge := &basetypes.Edge{From: nodes[0].ID, To: nodes[4].ID, Kind: basetypes.EdgeReferences, SourceFile: "sample.go", Line: 7, SourceCol: 6, Origin: basetypes.OriginASTResolved}
	g.AddEdge(edge)
	ref := nodeLocation(root, nodes[0])
	ref.Range.Start = lspclient.Position{Line: 6, Character: 5}
	ref.Range.End = ref.Range.Start
	result := &semtypes.EnrichResult{}
	require.NoError(t, p.applyReferenceLocations(t.Context(), g, locator, root, nodes[0], edge, nodes[4], []lspclient.Location{ref}, result))
	require.Greater(t, result.EdgesConfirmed, 0)
	source, err := findEdgeSourceNode(t.Context(), g, locator, edge)
	require.NoError(t, err)
	require.Equal(t, nodes[0].ID, source.ID)
	server := newFakeLSPServer()
	server.handle("textDocument/references", func(json.RawMessage) (any, *lspclient.JSONRPCError) { return []lspclient.Location{ref}, nil })
	connected, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	require.NoError(t, connected.enrichPhaseReferences(context.Background(), g, locator, root, []enrichTarget{{node: nodes[0], edge: edge}}, result))
}
