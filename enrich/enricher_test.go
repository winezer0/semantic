package enrich

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
)

func TestConfirmEdge(t *testing.T) {
	t.Parallel()
	e := &basetypes.Edge{
		From:   resolvedTestID(basetypes.KindFunction, "Foo", "a.go"),
		To:     resolvedTestID(basetypes.KindFunction, "Bar", "b.go"),
		Kind:   basetypes.EdgeCalls,
		Origin: basetypes.OriginASTInferred,
	}

	ConfirmEdge(e, "test-provider")

	assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
	assert.Equal(t, "test-provider", e.Meta[basetypes.MetaSemanticSource])
}

func TestAddSemanticEdgeWithOrigin(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: barID, Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})

	e := AddSemanticEdge(context.Background(),
		g, fooID, barID, basetypes.EdgeCalls,
		"a.go", 10, "test", basetypes.OriginLSPResolved,
	)

	assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
	assert.Equal(t, "test", e.Meta[basetypes.MetaSemanticSource])
	assert.Equal(t, basetypes.OriginLSPResolved, e.Origin)

	// Verify it's in the graph.
	edges := testgraph.OutEdges(context.Background(), g, fooID)
	require.Len(t, edges, 1)
	assert.Equal(t, barID, edges[0].To)
}

// TestAddSemanticReferenceCarriesTypeContext verifies fallback references remain explainable.
func TestAddSemanticReferenceCarriesTypeContext(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	typeID := resolvedTestID(basetypes.KindType, "Type", "b.go")
	handlerID := resolvedTestID(basetypes.KindFunction, "handler", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: typeID, Kind: basetypes.KindType, Name: "Type", FilePath: "b.go"})
	g.AddNode(&basetypes.Node{ID: handlerID, Kind: basetypes.KindFunction, Name: "handler", FilePath: "b.go"})

	e := AddSemanticEdge(context.Background(), g, fooID, typeID, basetypes.EdgeReferences,
		"a.go", 10, "test", basetypes.OriginLSPResolved)

	require.NotNil(t, e)
	assert.Equal(t, basetypes.RefContextType, e.Meta[basetypes.MetaRefContext])
	callback := AddSemanticEdge(context.Background(), g, fooID, handlerID, basetypes.EdgeReferences,
		"a.go", 11, "test", basetypes.OriginLSPResolved)
	require.NotNil(t, callback)
	assert.Equal(t, basetypes.RefContextCallback, callback.Meta[basetypes.MetaRefContext])
}

// TestAddSemanticEdgeWithOriginRejectsInvalidInput verifies explicit provenance validation.
func TestAddSemanticEdgeWithOriginRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	tests := []struct {
		name   string
		graph  graph_memory.ContextStore
		origin string
	}{
		{name: "nil store", graph: nil, origin: basetypes.OriginLSPResolved},
		{name: "empty origin", graph: g, origin: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			edge := AddSemanticEdge(context.Background(),
				test.graph, "a", "b", basetypes.EdgeCalls,
				"a.go", 1, "test", test.origin,
			)
			assert.Nil(t, edge)
		})
	}
}

func TestFindMatchingEdge(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: barID, Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: fooID, To: barID, Kind: basetypes.EdgeCalls})

	found, _ := FindMatchingEdge(context.Background(), g, fooID, barID, basetypes.EdgeCalls)
	assert.NotNil(t, found)

	notFound, _ := FindMatchingEdge(context.Background(), g, fooID, barID, basetypes.EdgeReferences)
	assert.Nil(t, notFound)
}

func TestFindMatchingEdgeByKinds(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	valueID := resolvedTestID(basetypes.KindVariable, "Value", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: valueID, Kind: basetypes.KindVariable, Name: "Value", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: fooID, To: valueID, Kind: basetypes.EdgeReads})

	found, err := FindMatchingEdgeByKinds(context.Background(), g, fooID, valueID, []basetypes.EdgeKind{
		basetypes.EdgeReferences, basetypes.EdgeReads,
	})
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, basetypes.EdgeReads, found.Kind)
}

func TestEnrichNodeMeta(t *testing.T) {
	t.Parallel()
	n := &basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Foo", "a.go"), Kind: basetypes.KindFunction, Name: "Foo"}

	EnrichNodeMeta(n, basetypes.MetaSemanticType, "func() error", "test")

	assert.Equal(t, "func() error", n.Meta[basetypes.MetaSemanticType])
	assert.Equal(t, "test", n.Meta[basetypes.MetaSemanticSource])
}

func TestNodesByLanguage(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Foo", "a.go"), Kind: basetypes.KindFunction, Name: "Foo", Language: "go"})
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Bar", "b.ts"), Kind: basetypes.KindFunction, Name: "Bar", Language: "typescript"})
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Baz", "c.go"), Kind: basetypes.KindFunction, Name: "Baz", Language: "go"})

	goNodes, _ := NodesByLanguage(context.Background(), g, "go")
	assert.Len(t, goNodes, 2)

	tsNodes, _ := NodesByLanguage(context.Background(), g, "typescript")
	assert.Len(t, tsNodes, 1)
}

func resolvedTestID(kind basetypes.NodeKind, name, filePath string) string {
	return testgraph.ResolvedNodeID(kind, name, filePath, "")
}
