package enrich

import (
	"context"
	"errors"
	"fmt"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

var (
	// ErrInvalidSemanticEdge reports an incomplete semantic edge request.
	ErrInvalidSemanticEdge = errors.New("invalid semantic edge")
	// ErrUnresolvedSemanticTarget reports a semantic edge targeting an unresolved placeholder.
	ErrUnresolvedSemanticTarget = errors.New("semantic edge target is unresolved")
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
func ConfirmEdgeInStore(ctx context.Context, g memstore.ContextStore, e *basetypes.Edge, provider string) error {
	if e == nil {
		return nil
	}
	return ConfirmEdgeInStoreWithOrigin(ctx, g, e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStoreWithOrigin upgrades an edge to high-confidence semantic level with the specified origin and persists mutable attributes.
func ConfirmEdgeInStoreWithOrigin(ctx context.Context, g memstore.ContextStore, e *basetypes.Edge, provider, origin string) error {
	if e == nil {
		return nil
	}
	if origin == "" {
		origin = originForSemanticKind(e.Kind)
	}
	if g == nil {
		e.Origin = origin
		applyEdgeConfirmation(e, provider)
		return nil
	}
	replacement := basetypes.CloneEdge(e)
	replacement.Origin = origin
	applyStructuredTargetSource(ctx, g, replacement)
	applyEdgeConfirmation(replacement, provider)
	mutation := basetypes.EdgeMutation{
		RemoveKeys:  []basetypes.EdgeKey{basetypes.EdgeKeyOf(e)},
		UpsertEdges: []*basetypes.Edge{replacement},
	}
	if err := g.ApplyEdgeMutationContext(ctx, mutation); err != nil {
		return fmt.Errorf("persist semantic edge confirmation: %w", err)
	}
	*e = *replacement
	return nil
}

// ReplaceAndConfirmEdge atomically replaces an edge target and persists semantic confirmation attributes.
func ReplaceAndConfirmEdge(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, target, provider, origin string) (*basetypes.Edge, error) {
	if g == nil || edge == nil || target == "" || basetypes.IsUnresolvedTarget(target) {
		return nil, ErrInvalidSemanticEdge
	}
	if origin == "" {
		origin = originForSemanticKind(edge.Kind)
	}
	replacement := basetypes.CloneEdge(edge)
	replacement.To = target
	replacement.Origin = origin
	applyStructuredTargetSource(ctx, g, replacement)
	applyEdgeConfirmation(replacement, provider)
	mutation := basetypes.EdgeMutation{
		RemoveKeys:  []basetypes.EdgeKey{basetypes.EdgeKeyOf(edge)},
		UpsertEdges: []*basetypes.Edge{replacement},
	}
	if err := g.ApplyEdgeMutationContext(ctx, mutation); err != nil {
		return nil, fmt.Errorf("replace and confirm semantic edge: %w", err)
	}
	*edge = *replacement
	return edge, nil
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

// SemanticEdgeSpec describes one semantic edge write without positional ambiguity.
type SemanticEdgeSpec struct {
	From       string
	To         string
	Kind       basetypes.EdgeKind
	SourceFile string
	Line       int
	SourceCol  *int
	Provider   string
	Origin     string
}

// SemanticReplacementResult reports the unique rows created or updated by a replacement.
type SemanticReplacementResult struct {
	Edges   []*basetypes.Edge
	Added   int
	Updated int
}

// AddSemanticEdge validates and persists a semantic edge with explicit provenance.
func AddSemanticEdge(ctx context.Context, g memstore.ContextStore, spec SemanticEdgeSpec) (*basetypes.Edge, error) {
	e, err := newSemanticEdge(ctx, g, spec)
	if err != nil {
		return nil, err
	}
	if err := g.ApplyEdgeMutationContext(ctx, basetypes.EdgeMutation{UpsertEdges: []*basetypes.Edge{e}}); err != nil {
		return nil, fmt.Errorf("persist semantic edge: %w", err)
	}
	return e, nil
}

// ReplaceSemanticEdge atomically replaces one edge occurrence with zero or more semantic edges.
func ReplaceSemanticEdge(ctx context.Context, g memstore.ContextStore, old *basetypes.Edge, specs []SemanticEdgeSpec) (SemanticReplacementResult, error) {
	if g == nil || old == nil {
		return SemanticReplacementResult{}, ErrInvalidSemanticEdge
	}
	edges := make([]*basetypes.Edge, 0, len(specs))
	byKey := make(map[basetypes.EdgeKey]int, len(specs))
	for _, spec := range specs {
		edge, err := newSemanticEdge(ctx, g, spec)
		if err != nil {
			return SemanticReplacementResult{}, err
		}
		key := basetypes.EdgeKeyOf(edge)
		if index, duplicate := byKey[key]; duplicate {
			edges[index] = edge
			continue
		}
		byKey[key] = len(edges)
		edges = append(edges, edge)
	}
	existing, err := memstore.ReadOutEdgesStrict(ctx, g, old.From)
	if err != nil {
		return SemanticReplacementResult{}, fmt.Errorf("read semantic replacement edges: %w", err)
	}
	existingKeys := make(map[basetypes.EdgeKey]struct{}, len(existing))
	for _, edge := range existing {
		existingKeys[basetypes.EdgeKeyOf(edge)] = struct{}{}
	}
	result := SemanticReplacementResult{Edges: edges}
	for _, edge := range edges {
		if _, exists := existingKeys[basetypes.EdgeKeyOf(edge)]; exists {
			result.Updated++
		} else {
			result.Added++
		}
	}
	mutation := basetypes.EdgeMutation{
		RemoveKeys:  []basetypes.EdgeKey{basetypes.EdgeKeyOf(old)},
		UpsertEdges: edges,
	}
	if err := g.ApplyEdgeMutationContext(ctx, mutation); err != nil {
		return SemanticReplacementResult{}, fmt.Errorf("replace semantic edge: %w", err)
	}
	return result, nil
}

// newSemanticEdge validates and constructs a semantic edge without persisting it.
func newSemanticEdge(ctx context.Context, g memstore.ContextStore, spec SemanticEdgeSpec) (*basetypes.Edge, error) {
	if g == nil || spec.From == "" || spec.To == "" || spec.Kind == "" || spec.Origin == "" {
		return nil, ErrInvalidSemanticEdge
	}
	if basetypes.IsUnresolvedTarget(spec.To) {
		return nil, ErrUnresolvedSemanticTarget
	}
	meta := map[string]any{
		basetypes.MetaSemanticSource: spec.Provider,
	}
	if spec.Kind == basetypes.EdgeReferences {
		if context := semanticReferenceContext(ctx, g, spec.To); context != "" {
			meta[basetypes.MetaRefContext] = context
		}
	}
	e := &basetypes.Edge{
		From:       spec.From,
		To:         spec.To,
		Kind:       spec.Kind,
		SourceFile: spec.SourceFile,
		Line:       spec.Line,
		Origin:     spec.Origin,
		Meta:       meta,
	}
	if spec.SourceCol != nil {
		e.SourceCol = *spec.SourceCol
	}
	applyStructuredTargetSource(ctx, g, e)
	return e, nil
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
	SourceCol  *int
}

// FindMatchingEdgeAt finds an edge at the specified source location.
func FindMatchingEdgeAt(ctx context.Context, g memstore.ContextStore, match EdgeLocationMatch) (*basetypes.Edge, error) {
	edges, err := g.GetOutEdgesContext(ctx, match.From)
	if err != nil {
		return nil, fmt.Errorf("read outgoing edges for %q: %w", match.From, err)
	}
	for _, edge := range edges {
		if edge.To == match.To && edge.Kind == match.Kind && edge.SourceFile == match.SourceFile && edge.Line == match.Line &&
			(match.SourceCol == nil || edge.SourceCol == *match.SourceCol) {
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
	err := g.ApplyEdgeMutationContext(ctx, basetypes.EdgeMutation{RemoveKeys: []basetypes.EdgeKey{basetypes.EdgeKeyOf(edge)}})
	return err == nil, err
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
