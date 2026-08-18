// Package graphread provides non-panicking graph reads for semantic providers.
// Callers that need to surface a storage failure should use the ContextStore
// methods directly and return their error. These helpers are limited to the
// enrichment paths that historically treated a missing read as an empty match.
package graphread

import (
	"context"
	"iter"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

func Node(ctx context.Context, store memstore.ContextStore, id string) *basetypes.Node {
	node, _ := store.GetNodeContext(ctx, id)
	return node
}

func OutEdges(ctx context.Context, store memstore.ContextStore, id string) []*basetypes.Edge {
	edges, _ := store.GetOutEdgesContext(ctx, id)
	return edges
}

func InEdges(ctx context.Context, store memstore.ContextStore, id string) []*basetypes.Edge {
	edges, _ := store.GetInEdgesContext(ctx, id)
	return edges
}

func AllNodes(ctx context.Context, store memstore.ContextStore) []*basetypes.Node {
	nodes, _ := store.AllNodesContext(ctx)
	return nodes
}

func AllEdges(ctx context.Context, store memstore.ContextStore) []*basetypes.Edge {
	edges, _ := store.AllEdgesContext(ctx)
	return edges
}

func FileNodes(ctx context.Context, store memstore.ContextStore, path string) []*basetypes.Node {
	nodes, _ := store.GetFileNodesContext(ctx, path)
	return nodes
}

func RepoNodes(ctx context.Context, store memstore.ContextStore, repo string) []*basetypes.Node {
	nodes, _ := store.GetRepoNodesContext(ctx, repo)
	return nodes
}

func NodesByName(ctx context.Context, store memstore.ContextStore, name string) []*basetypes.Node {
	nodes, _ := store.FindNodesByNameContext(ctx, name)
	return nodes
}

func NodesByNameInRepo(ctx context.Context, store memstore.ContextStore, name, repo string) []*basetypes.Node {
	nodes, _ := store.FindNodesByNameInRepoContext(ctx, name, repo)
	return nodes
}

func EdgesByKind(ctx context.Context, store memstore.ContextStore, kind basetypes.EdgeKind) iter.Seq[*basetypes.Edge] {
	return func(yield func(*basetypes.Edge) bool) {
		edges, _ := store.EdgesByKindContext(ctx, kind)
		for _, edge := range edges {
			if !yield(edge) {
				return
			}
		}
	}
}
