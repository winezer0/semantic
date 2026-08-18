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
		From:            "a.go::Foo",
		To:              "b.go::Bar",
		Kind:            basetypes.EdgeCalls,
		Confidence:      0.6,
		ConfidenceLabel: "INFERRED",
	}

	ConfirmEdge(e, "test-provider")

	assert.Equal(t, 1.0, e.Confidence)
	assert.Equal(t, basetypes.ConfLabelExtracted, e.ConfidenceLabel)
	assert.Equal(t, "test-provider", e.Meta[basetypes.MetaSemanticSource])
}

func TestAddSemanticEdgeWithOrigin(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: "a.go::Foo", Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: "b.go::Bar", Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})

	e := AddSemanticEdge(context.Background(),
		g, "a.go::Foo", "b.go::Bar", basetypes.EdgeCalls,
		"a.go", 10, "test", basetypes.OriginLSPResolved,
	)

	assert.Equal(t, 1.0, e.Confidence)
	assert.Equal(t, basetypes.ConfLabelExtracted, e.ConfidenceLabel)
	assert.Equal(t, "test", e.Meta[basetypes.MetaSemanticSource])
	assert.Equal(t, basetypes.OriginLSPResolved, e.Origin)

	// Verify it's in the graph.
	edges := testgraph.OutEdges(context.Background(), g, "a.go::Foo")
	require.Len(t, edges, 1)
	assert.Equal(t, "b.go::Bar", edges[0].To)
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

func TestRefuteEdge(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: "a.go::Foo", Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: "b.go::Bar", Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: "a.go::Foo", To: "b.go::Bar", Kind: basetypes.EdgeCalls, Confidence: 0.5})

	e := &basetypes.Edge{From: "a.go::Foo", To: "b.go::Bar", Kind: basetypes.EdgeCalls}
	removed := RefuteEdge(context.Background(), g, e)

	assert.True(t, removed)
	assert.Empty(t, testgraph.OutEdges(context.Background(), g, "a.go::Foo"))
}

func TestFindMatchingEdge(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: "a.go::Foo", Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: "b.go::Bar", Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: "a.go::Foo", To: "b.go::Bar", Kind: basetypes.EdgeCalls})

	found, _ := FindMatchingEdge(context.Background(), g, "a.go::Foo", "b.go::Bar", basetypes.EdgeCalls)
	assert.NotNil(t, found)

	notFound, _ := FindMatchingEdge(context.Background(), g, "a.go::Foo", "b.go::Bar", basetypes.EdgeReferences)
	assert.Nil(t, notFound)
}

func TestEnrichNodeMeta(t *testing.T) {
	t.Parallel()
	n := &basetypes.Node{ID: "a.go::Foo", Kind: basetypes.KindFunction, Name: "Foo"}

	EnrichNodeMeta(n, basetypes.MetaSemanticType, "func() error", "test")

	assert.Equal(t, "func() error", n.Meta[basetypes.MetaSemanticType])
	assert.Equal(t, "test", n.Meta[basetypes.MetaSemanticSource])
}

func TestNodesByLanguage(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: "a.go::Foo", Kind: basetypes.KindFunction, Name: "Foo", Language: "go"})
	g.AddNode(&basetypes.Node{ID: "b.ts::Bar", Kind: basetypes.KindFunction, Name: "Bar", Language: "typescript"})
	g.AddNode(&basetypes.Node{ID: "c.go::Baz", Kind: basetypes.KindFunction, Name: "Baz", Language: "go"})

	goNodes, _ := NodesByLanguage(context.Background(), g, "go")
	assert.Len(t, goNodes, 2)

	tsNodes, _ := NodesByLanguage(context.Background(), g, "typescript")
	assert.Len(t, tsNodes, 1)
}
