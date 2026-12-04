package lspprovider

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// TestEnrichmentHierarchyPipeline validates protocol-to-graph direction across every phase.
func TestEnrichmentHierarchyPipeline(t *testing.T) {
	root, g, nodes := providerGraph(t)
	server := newFakeLSPServer()
	callItem := func(node *basetypes.Node) lspclient.CallHierarchyItem {
		location := nodeLocation(root, node)
		return lspclient.CallHierarchyItem{Name: node.Name, URI: location.URI, SelectionRange: location.Range}
	}
	typeItem := func(node *basetypes.Node) lspclient.TypeHierarchyItem {
		location := nodeLocation(root, node)
		return lspclient.TypeHierarchyItem{Name: node.Name, URI: location.URI, SelectionRange: location.Range}
	}
	server.handle("textDocument/prepareCallHierarchy", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.CallHierarchyPrepareParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Position.Line == 4 {
			return []lspclient.CallHierarchyItem{callItem(nodes[0])}, nil
		}
		return []lspclient.CallHierarchyItem{callItem(nodes[1])}, nil
	})
	server.handle("callHierarchy/outgoingCalls", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.CallHierarchyOutgoingCallsParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Item.Name == "Caller" {
			return []lspclient.CallHierarchyOutgoingCall{{To: callItem(nodes[1]), FromRanges: []lspclient.Range{{Start: lspclient.Position{Line: 5, Character: 1}, End: lspclient.Position{Line: 5, Character: 7}}}}}, nil
		}
		return nil, nil
	})
	server.handle("callHierarchy/incomingCalls", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.CallHierarchyIncomingCallsParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Item.Name == "Target" {
			return []lspclient.CallHierarchyIncomingCall{{From: callItem(nodes[0]), FromRanges: []lspclient.Range{{Start: lspclient.Position{Line: 5, Character: 1}, End: lspclient.Position{Line: 5, Character: 7}}}}}, nil
		}
		return nil, nil
	})
	server.handle("textDocument/prepareTypeHierarchy", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.TypeHierarchyPrepareParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Position.Line == 16 {
			return []lspclient.TypeHierarchyItem{typeItem(nodes[3])}, nil
		}
		return []lspclient.TypeHierarchyItem{typeItem(nodes[2])}, nil
	})
	server.handle("typeHierarchy/supertypes", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.TypeHierarchySupertypesParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Item.Name == "Concrete" {
			return []lspclient.TypeHierarchyItem{typeItem(nodes[2])}, nil
		}
		return nil, nil
	})
	server.handle("typeHierarchy/subtypes", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
		var request lspclient.TypeHierarchySubtypesParams
		require.NoError(t, json.Unmarshal(params, &request))
		if request.Item.Name == "Contract" {
			return []lspclient.TypeHierarchyItem{typeItem(nodes[3])}, nil
		}
		return nil, nil
	})
	server.handle("textDocument/implementation", func(json.RawMessage) (any, *lspclient.JSONRPCError) {
		return []lspclient.Location{nodeLocation(root, nodes[3])}, nil
	})
	p, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	p.caps.CallHierarchyProvider, p.caps.TypeHierarchyProvider = true, true
	result, err := p.Enrich(t.Context(), g, root)
	require.NoError(t, err)
	require.GreaterOrEqual(t, result.EdgesAdded, 2)
	edges, err := g.AllEdgesContext(t.Context())
	require.NoError(t, err)
	var calls, implements bool
	for _, edge := range edges {
		if edge.Kind == basetypes.EdgeCalls {
			require.Equal(t, nodes[0].ID, edge.From)
			require.Equal(t, nodes[1].ID, edge.To)
			require.Equal(t, 6, edge.Line)
			require.Equal(t, 2, edge.SourceCol)
			calls = true
		}
		if edge.Kind == basetypes.EdgeImplements {
			require.Equal(t, nodes[3].ID, edge.From)
			require.Equal(t, nodes[2].ID, edge.To)
			implements = true
		}
	}
	require.True(t, calls)
	require.True(t, implements)
	locator, err := newNodeLocator(t.Context(), g, nil)
	require.NoError(t, err)
	require.NoError(t, p.linkTypeHierarchy(t.Context(), g, root, locator, nodes[3], typeItem(nodes[3]), true, &semtypes.EnrichResult{}))
	require.NoError(t, p.recordHierarchyCall(t.Context(), g, root, locator, nodes[0], callItem(nodes[2]), nil, true, &semtypes.EnrichResult{}))
}

// TestLocatorBoundaries selects the narrowest enclosing declaration and rejects absent locations.
func TestLocatorBoundaries(t *testing.T) {
	root, g, nodes := providerGraph(t)
	g.AddNode(&basetypes.Node{ID: "UNRS::placeholder", Name: "placeholder", FilePath: "sample.go", Language: "go"})
	g.AddNode(&basetypes.Node{ID: "foreign", Name: "Foreign", FilePath: "sample.go", Language: "python"})
	locator, err := newNodeLocator(t.Context(), g, []string{"go"})
	require.NoError(t, err)
	require.Equal(t, nodes[0], locator.matchReferenceContainer("sample.go", 7))
	require.Equal(t, nodes[1], locator.matchPathRangeName("sample.go", 11, 10, "Target"))
	require.Nil(t, locator.matchPathRangeName("", 1, 1, ""))
	require.Nil(t, locator.matchPathRangeName("missing.go", 1, 1, ""))
	require.Equal(t, nodes[0], bestMatchingNode([]*basetypes.Node{nil, nodes[0]}, 6, 6))
	require.Nil(t, bestMatchingNode(nodes, 100, 100))
	require.Equal(t, nodes[1], locator.matchReferenceContainer("sample.go", 12))
	require.Equal(t, 0, effectiveEndLine(nil))
	require.Equal(t, 0, nodeSpan(nil))
	require.Equal(t, 0, nodeSpan(&basetypes.Node{StartLine: 4, EndLine: 1}))
	require.Equal(t, 4, effectiveEndLine(&basetypes.Node{StartLine: 4}))
	require.True(t, rangesOverlap(5, 1, 5, 1))
	require.False(t, nodeContainsLine(nil, 1))
	require.False(t, isReferenceContainerKind(basetypes.KindVariable))
	require.Equal(t, nodes[2], locator.matchLocation(root, nodeLocation(root, nodes[2])))
	line, column, err := hierarchyCallLocation(nil, 6, nil, basetypes.SourcePositionEncodingUTF16)
	require.NoError(t, err)
	require.Equal(t, 6, line)
	require.Nil(t, column)
	coordinates := basetypes.NewSourceCoordinateMap([]byte("x\n"))
	line, column, err = hierarchyCallLocation([]lspclient.Range{{Start: lspclient.Position{Line: -1}, End: lspclient.Position{Line: -1}}}, 6, coordinates, basetypes.SourcePositionEncodingUTF16)
	require.Error(t, err)
	require.Equal(t, 6, line)
	require.Nil(t, column)
}
