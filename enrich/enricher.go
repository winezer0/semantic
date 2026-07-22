package enrich

import (
	"github.com/winezer0/codeindex/graph/graph_store"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// ConfirmEdge upgrades the confidence of an edge to extracted level and records the semantic data source.
// The origin is set to LSP level (interface implementation edges are marked as lsp_dispatch, others as lsp_resolved).
// Only compiler/type-system semantic services call ConfirmEdge.
func ConfirmEdge(e *basetypes.Edge, provider string) {
	applyEdgeConfirmation(e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStore upgrades an edge to high-confidence semantic level and persists mutable attributes through the storage backend.
func ConfirmEdgeInStore(g memstore.Store, e *basetypes.Edge, provider string) {
	if e == nil {
		return
	}
	ConfirmEdgeInStoreWithOrigin(g, e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStoreWithOrigin upgrades an edge to high-confidence semantic level with the specified origin and persists mutable attributes.
func ConfirmEdgeInStoreWithOrigin(g memstore.Store, e *basetypes.Edge, provider, origin string) {
	if e == nil {
		return
	}
	if origin == "" {
		origin = originForSemanticKind(e.Kind)
	}
	if g != nil {
		g.SetEdgeProvenance(e, origin)
		applyStructuredTargetSource(g, e)
	}
	applyEdgeConfirmation(e, provider, origin)
	if g == nil {
		return
	}
	if persister, ok := g.(graph_store.EdgePersister); ok {
		persister.PersistEdgeAttributes(e)
	}
}

// applyEdgeConfirmation sets edge confirmation attributes; the caller is responsible for persisting the storage backend as needed.
func applyEdgeConfirmation(e *basetypes.Edge, provider, origin string) {
	if e == nil {
		return
	}
	e.Confidence = 1.0
	e.ConfidenceLabel = basetypes.ConfLabelExtracted
	e.Origin = origin
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = provider
}

// RefuteEdge removes a misclassified edge from the code relationship graph.
// Returns true if the edge was successfully removed.
func RefuteEdge(g memstore.Store, e *basetypes.Edge) bool {
	return g.RemoveEdge(e.From, e.To, e.Kind)
}

// AddSemanticEdge adds a new code relationship edge identified through semantic analysis.
// The origin is uniformly marked at LSP trust level (see ConfirmEdge for details).
// If the target is an UNRS placeholder, the edge is rejected and nil is returned to prevent UNRS leakage.
func AddSemanticEdge(g memstore.Store, from, to string, kind basetypes.EdgeKind, filePath string, line int, provider string) *basetypes.Edge {
	if from == "" || basetypes.IsUnresolvedTarget(to) {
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
		Origin:          originForSemanticKind(kind),  // Assign LSP origin based on relationship type.
		Meta: map[string]any{
			basetypes.MetaSemanticSource: provider,
		},
	}
	applyStructuredTargetSource(g, e)
	g.AddEdge(e)
	return e
}

// applyStructuredTargetSource copies the target node's source to the edge's structured source field.
func applyStructuredTargetSource(g memstore.Store, edge *basetypes.Edge) {
	if g == nil || edge == nil {
		return
	}
	target := g.GetNode(edge.To)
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
func FindMatchingEdge(g memstore.Store, from, to string, kind basetypes.EdgeKind) *basetypes.Edge {
	edges := g.GetOutEdges(from)
	for _, e := range edges {
		if e.To == to && e.Kind == kind {
			return e
		}
	}
	return nil
}

// FindEdgeByTarget finds any edge from the specified source to the target node (regardless of relationship type).
func FindEdgeByTarget(g memstore.Store, from, to string) *basetypes.Edge {
	edges := g.GetOutEdges(from)
	for _, e := range edges {
		if e.To == to {
			return e
		}
	}
	return nil
}

// NodesByLanguage filters and returns all nodes in the code graph belonging to the specified language.
func NodesByLanguage(g memstore.Store, language string) []*basetypes.Node {
	var result []*basetypes.Node
	for _, n := range g.AllNodes() {
		if n.Language == language {
			result = append(result, n)
		}
	}
	return result
}

// EdgesByLanguage returns all edges whose source node belongs to the specified language.
func EdgesByLanguage(g memstore.Store, language string) []*basetypes.Edge {
	var result []*basetypes.Edge
	for _, e := range g.AllEdges() {
		fromNode := g.GetNode(e.From)
		if fromNode != nil && fromNode.Language == language {
			result = append(result, e)
		}
	}
	return result
}
