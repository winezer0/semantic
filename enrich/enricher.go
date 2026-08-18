package enrich

import (
	"context"
	"fmt"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// ConfirmEdge upgrades the confidence of an edge to extracted level and records the semantic data source.
// The origin is set to LSP level (interface implementation edges are marked as lsp_dispatch, others as lsp_resolved).
// Only compiler/type-system semantic services call ConfirmEdge.
func ConfirmEdge(e *basetypes.Edge, provider string) {
	if e == nil {
		return
	}
	e.Origin = originForSemanticKind(e.Kind)
	applyEdgeConfirmation(e, provider)
}

// ConfirmEdgeInStore upgrades an edge to high-confidence semantic level and persists mutable attributes through the storage backend.
func ConfirmEdgeInStore(ctx context.Context, g memstore.ContextStore, e *basetypes.Edge, provider string) {
	if e == nil {
		return
	}
	ConfirmEdgeInStoreWithOrigin(ctx, g, e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStoreWithOrigin upgrades an edge to high-confidence semantic level with the specified origin and persists mutable attributes.
func ConfirmEdgeInStoreWithOrigin(ctx context.Context, g memstore.ContextStore, e *basetypes.Edge, provider, origin string) {
	if e == nil {
		return
	}
	if origin == "" {
		origin = originForSemanticKind(e.Kind)
	}
	if g != nil {
		_, _ = g.SetEdgeProvenanceContext(ctx, e, origin)
		applyStructuredTargetSource(ctx, g, e)
	} else {
		e.Origin = origin
	}
	applyEdgeConfirmation(e, provider)
	if g == nil {
		return
	}
	_ = g.PersistEdgeAttributesContext(ctx, e)
}

// applyEdgeConfirmation sets edge confirmation attributes; the caller is responsible for persisting the storage backend as needed.
func applyEdgeConfirmation(e *basetypes.Edge, provider string) {
	if e == nil {
		return
	}
	e.Confidence = 1.0
	e.ConfidenceLabel = basetypes.ConfLabelExtracted
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = provider
}

// RefuteEdge removes a misclassified edge from the code relationship graph.
// Returns true if the edge was successfully removed.
func RefuteEdge(ctx context.Context, g memstore.ContextStore, e *basetypes.Edge) bool {
	removed, _ := g.RemoveEdgeContext(ctx, e.From, e.To, e.Kind)
	return removed
}

// AddSemanticEdge adds a semantic edge with explicit provenance.
// If the target is an UNRS placeholder, the edge is rejected and nil is returned to prevent UNRS leakage.
func AddSemanticEdge(
	ctx context.Context,
	g memstore.ContextStore,
	from, to string,
	kind basetypes.EdgeKind,
	filePath string,
	line int,
	provider string,
	origin string,
) *basetypes.Edge {
	if g == nil || from == "" || origin == "" || basetypes.IsUnresolvedTarget(to) {
		return nil
	}
	e := &basetypes.Edge{
		From:            from,
		To:              to,
		Kind:            kind,
		SourceFile:      filePath,
		Line:            line,
		Confidence:      1.0,                          // Full confidence, representing complete trust.
		ConfidenceLabel: basetypes.ConfLabelExtracted, // Confidence label: precisely extracted by semantic tool.
		Origin:          origin,
		Meta: map[string]any{
			basetypes.MetaSemanticSource: provider,
		},
	}
	applyStructuredTargetSource(ctx, g, e)
	if err := g.AddEdgeContext(ctx, e); err != nil {
		return nil
	}
	return e
}

// applyStructuredTargetSource copies the target node's source to the edge's structured source field.
func applyStructuredTargetSource(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge) {
	if g == nil || edge == nil {
		return
	}
	target, _ := memstore.ReadNodeStrict(ctx, g, edge.To)
	if target != nil {
		edge.Source = target.Source
	}
}

// originForSemanticKind maps the relationship type to the corresponding LSP trust-level origin.
// Interface-to-implementation matching is a dispatch relationship (one more level of indirection
// compared to direct references), marked as lsp_dispatch.
// Regular direct symbol references are marked as lsp_resolved.
// Method overrides are method-level dispatch, grouped with interface implementations.
func originForSemanticKind(kind basetypes.EdgeKind) string {
	if kind == basetypes.EdgeImplements || kind == basetypes.EdgeOverrides {
		return basetypes.OriginLSPDispatch
	}
	return basetypes.OriginLSPResolved
}

// EnrichNodeMeta adds semantic type metadata to a code node.
func EnrichNodeMeta(n *basetypes.Node, key string, value any, provider string) {
	if n.Meta == nil {
		n.Meta = make(map[string]any)
	}
	n.Meta[key] = value
	n.Meta[basetypes.MetaSemanticSource] = provider
}

// FindMatchingEdge finds an existing edge between two nodes with the specified relationship type.
func FindMatchingEdge(ctx context.Context, g memstore.ContextStore, from string, to string, kind basetypes.EdgeKind) (*basetypes.Edge, error) {
	edges, err := g.GetOutEdgesContext(ctx, from)
	if err != nil {
		return nil, fmt.Errorf("read outgoing edges for %q: %w", from, err)
	}
	for _, e := range edges {
		if e.To == to && e.Kind == kind {
			return e, nil
		}
	}
	return nil, nil
}

// FindEdgeByTarget finds any edge from the specified source to the target node (regardless of relationship type).
func FindEdgeByTarget(ctx context.Context, g memstore.ContextStore, from, to string) (*basetypes.Edge, error) {
	edges, err := g.GetOutEdgesContext(ctx, from)
	if err != nil {
		return nil, fmt.Errorf("read outgoing edges for %q: %w", from, err)
	}
	for _, e := range edges {
		if e.To == to {
			return e, nil
		}
	}
	return nil, nil
}

// NodesByLanguage filters and returns all nodes in the code graph belonging to the specified language.
func NodesByLanguage(ctx context.Context, g memstore.ContextStore, language string) ([]*basetypes.Node, error) {
	var result []*basetypes.Node
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read all nodes: %w", err)
	}
	for _, n := range nodes {
		if n.Language == language {
			result = append(result, n)
		}
	}
	return result, nil
}

// EdgesByLanguage returns all edges whose source node belongs to the specified language.
func EdgesByLanguage(ctx context.Context, g memstore.ContextStore, language string) ([]*basetypes.Edge, error) {
	var result []*basetypes.Edge
	edges, err := g.AllEdgesContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read all edges: %w", err)
	}
	for _, e := range edges {
		fromNode, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return nil, fmt.Errorf("read edge source node %q: %w", e.From, err)
		}
		if fromNode != nil && fromNode.Language == language {
			result = append(result, e)
		}
	}
	return result, nil
}
