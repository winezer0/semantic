// Package testgraph contains explicit graph assertions used by semantic tests.
package testgraph

import (
	"context"
	"iter"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// ResolvedNodeID returns a canonical resolved node ID for semantic test graphs.
func ResolvedNodeID(kind basetypes.NodeKind, name, filePath, language string) string {
	return basetypes.ToNode{
		NodeKind: kind, Name: name, FilePath: filePath, Language: language, IsResolved: true,
	}.ToNodeID()
}

func Node(ctx context.Context, store memstore.ContextStore, id string) *basetypes.Node {
	node, err := store.GetNodeContext(ctx, id)
	if err != nil {
		panic(err)
	}
	return node
}
func OutEdges(ctx context.Context, store memstore.ContextStore, id string) []*basetypes.Edge {
	edges, err := store.GetOutEdgesContext(ctx, id)
	if err != nil {
		panic(err)
	}
	return edges
}
func InEdges(ctx context.Context, store memstore.ContextStore, id string) []*basetypes.Edge {
	edges, err := store.GetInEdgesContext(ctx, id)
	if err != nil {
		panic(err)
	}
	return edges
}
func AllNodes(ctx context.Context, store memstore.ContextStore) []*basetypes.Node {
	nodes, err := store.AllNodesContext(ctx)
	if err != nil {
		panic(err)
	}
	return nodes
}
func AllEdges(ctx context.Context, store memstore.ContextStore) []*basetypes.Edge {
	edges, err := store.AllEdgesContext(ctx)
	if err != nil {
		panic(err)
	}
	return edges
}
func NodesByName(ctx context.Context, store memstore.ContextStore, name string) []*basetypes.Node {
	nodes, err := store.FindNodesByNameContext(ctx, name)
	if err != nil {
		panic(err)
	}
	return nodes
}
func NodesByNameInRepo(ctx context.Context, store memstore.ContextStore, name, repo string) []*basetypes.Node {
	nodes, err := store.FindNodesByNameContext(ctx, name)
	if err != nil {
		panic(err)
	}
	if repo == "" {
		return nodes
	}
	filtered := make([]*basetypes.Node, 0, len(nodes))
	for _, node := range nodes {
		if node != nil && node.RepoPrefix == repo {
			filtered = append(filtered, node)
		}
	}
	return filtered
}
func EdgesByKind(ctx context.Context, store memstore.ContextStore, kind basetypes.EdgeKind) iter.Seq[*basetypes.Edge] {
	return func(yield func(*basetypes.Edge) bool) {
		edges, err := store.EdgesByKindContext(ctx, kind)
		if err != nil {
			panic(err)
		}
		for _, edge := range edges {
			if !yield(edge) {
				return
			}
		}
	}
}
