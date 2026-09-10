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
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = provider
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
	meta := map[string]any{
		basetypes.MetaSemanticSource: provider,
	}
	if kind == basetypes.EdgeReferences {
		if context := semanticReferenceContext(ctx, g, to); context != "" {
			meta[basetypes.MetaRefContext] = context
		}
	}
	e := &basetypes.Edge{
		From:       from,
		To:         to,
		Kind:       kind,
		SourceFile: filePath,
		Line:       line,
		Origin:     origin,
		Meta:       meta,
	}
	applyStructuredTargetSource(ctx, g, e)
	if err := g.AddEdgeContext(ctx, e); err != nil {
		return nil
	}
	return e
}

// semanticReferenceContext classifies a fallback reference from its resolved target kind.
func semanticReferenceContext(ctx context.Context, g memstore.ContextStore, targetID string) string {
	if g == nil || targetID == "" {
		return ""
	}
	target, _ := g.GetNodeContext(ctx, targetID)
	if target == nil {
		return ""
	}
	switch {
	case basetypes.IsTypeLikeNodeKind(target.Kind):
		return basetypes.RefContextType
	case basetypes.IsValueLikeNodeKind(target.Kind):
		return basetypes.RefContextValue
	case basetypes.IsCallableNodeKind(target.Kind):
		return basetypes.RefContextCallback
	default:
		return ""
	}
}

// applyStructuredTargetSource copies the target node's structured classification to the edge.
func applyStructuredTargetSource(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge) {
	if g == nil || edge == nil {
		return
	}
	target, _ := memstore.ReadNodeStrict(ctx, g, edge.To)
	if target != nil {
		edge.TargetModuleClass = target.ModuleClass
		edge.ResolutionState = target.ResolutionState
		edge.BoundaryKind = target.BoundaryKind
	}
}

// originForSemanticKind maps the relationship type to the corresponding LSP trust-level origin.
// Interface-to-implementation matching is a dispatch relationship (one more level of indirection
// compared to direct references), marked as lsp_dispatch.
// Regular direct symbol references are marked as lsp_resolved.
func originForSemanticKind(kind basetypes.EdgeKind) string {
	if kind == basetypes.EdgeImplements {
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
	return FindMatchingEdgeByKinds(ctx, g, from, to, []basetypes.EdgeKind{kind})
}

// EdgeLocationMatch identifies one occurrence-sensitive logical edge.
type EdgeLocationMatch struct {
	From       string
	To         string
	Kind       basetypes.EdgeKind
	SourceFile string
	Line       int
}

// FindMatchingEdgeAt finds an edge at the specified source location.
func FindMatchingEdgeAt(ctx context.Context, g memstore.ContextStore, match EdgeLocationMatch) (*basetypes.Edge, error) {
	edges, err := g.GetOutEdgesContext(ctx, match.From)
	if err != nil {
		return nil, fmt.Errorf("read outgoing edges for %q: %w", match.From, err)
	}
	for _, edge := range edges {
		if edge.To == match.To && edge.Kind == match.Kind && edge.SourceFile == match.SourceFile && edge.Line == match.Line {
			return edge, nil
		}
	}
	return nil, nil
}

// RemoveEdgeExact removes one complete logical edge identity.
func RemoveEdgeExact(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge) (bool, error) {
	if edge == nil {
		return false, nil
	}
	removed, err := g.RemoveEdgesByKeyContext(ctx, []basetypes.EdgeKey{basetypes.EdgeKeyOf(edge)})
	return removed == 1, err
}

// FindMatchingEdgeByKinds finds an existing edge whose relationship type is one of the supplied kinds.
func FindMatchingEdgeByKinds(ctx context.Context, g memstore.ContextStore, from, to string, kinds []basetypes.EdgeKind) (*basetypes.Edge, error) {
	edges, err := g.GetOutEdgesContext(ctx, from)
	if err != nil {
		return nil, fmt.Errorf("read outgoing edges for %q: %w", from, err)
	}
	for _, e := range edges {
		if e.To != to {
			continue
		}
		for _, kind := range kinds {
			if e.Kind == kind {
				return e, nil
			}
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
