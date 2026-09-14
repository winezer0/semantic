package enrich

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/modelutils/edgevalidation"
)

// ErrTypeCandidateLimit reports that one provider slot reached its persisted candidate bound.
var ErrTypeCandidateLimit = errors.New("type candidate provider slot limit reached")

// TypeCandidateBatchResult reports deterministic candidate admission.
type TypeCandidateBatchResult struct {
	Edges    []*basetypes.Edge
	Added    int
	Existing int
	Rejected int
}

type providerSlotState struct {
	existing *basetypes.Edge
	weakest  *basetypes.Edge
	count    int
}

// AddTypeCandidates validates, sorts, deduplicates, and persists one provider candidate batch.
func AddTypeCandidates(ctx context.Context, g memstore.ContextStore, candidates []basetypes.TypeCandidate, provider, origin string) (TypeCandidateBatchResult, error) {
	ordered := append([]basetypes.TypeCandidate(nil), candidates...)
	sort.SliceStable(ordered, func(i, j int) bool {
		leftSlot, rightSlot := candidateSlotKey(ordered[i]), candidateSlotKey(ordered[j])
		if leftSlot != rightSlot {
			return leftSlot < rightSlot
		}
		leftPriority, rightPriority := basetypes.TypeCandidatePriority(ordered[i]), basetypes.TypeCandidatePriority(ordered[j])
		if leftPriority != rightPriority {
			return leftPriority > rightPriority
		}
		return candidateStableKey(ordered[i]) < candidateStableKey(ordered[j])
	})
	result := TypeCandidateBatchResult{Edges: make([]*basetypes.Edge, 0, len(ordered))}
	seen := make(map[string]struct{}, len(ordered))
	perSlot := make(map[string]int)
	for _, candidate := range ordered {
		key := candidateLogicalKey(candidate)
		if _, exists := seen[key]; exists {
			result.Existing++
			continue
		}
		seen[key] = struct{}{}
		slot := candidateSlotKey(candidate)
		if perSlot[slot] >= basetypes.MaxTypeCandidatesPerProviderSlot {
			result.Rejected++
			continue
		}
		perSlot[slot]++
		edge, added, err := persistTypeCandidate(ctx, g, candidate, provider, origin)
		if errors.Is(err, ErrTypeCandidateLimit) {
			result.Rejected++
			continue
		}
		if err != nil {
			return TypeCandidateBatchResult{}, err
		}
		result.Edges = append(result.Edges, edge)
		if added {
			result.Added++
		} else {
			result.Existing++
		}
	}
	return result, nil
}

// AddTypeCandidate persists one structured semantic type candidate idempotently.
func AddTypeCandidate(ctx context.Context, g memstore.ContextStore, candidate basetypes.TypeCandidate, provider, origin string) (*basetypes.Edge, error) {
	result, err := AddTypeCandidates(ctx, g, []basetypes.TypeCandidate{candidate}, provider, origin)
	if err != nil {
		return nil, err
	}
	if len(result.Edges) == 0 {
		return nil, ErrTypeCandidateLimit
	}
	return result.Edges[0], nil
}

// persistTypeCandidate validates and persists one candidate while reporting whether it was newly added.
func persistTypeCandidate(ctx context.Context, g memstore.ContextStore, candidate basetypes.TypeCandidate, provider, origin string) (*basetypes.Edge, bool, error) {
	if g == nil {
		return nil, false, fmt.Errorf("type candidate store is nil")
	}
	if err := basetypes.ValidateTypeCandidate(candidate); err != nil {
		return nil, false, err
	}
	if provider == "" || origin == "" {
		return nil, false, fmt.Errorf("type candidate requires provider and origin")
	}
	edge := typeCandidateEdge(candidate, provider, origin)
	if err := edgevalidation.Validate(edge); err != nil {
		return nil, false, err
	}
	state, err := inspectProviderSlot(ctx, g, edge, provider)
	if err != nil {
		return nil, false, err
	}
	if state.existing != nil && edgeHasSemanticProvider(state.existing, provider) {
		if mergeTypeCandidateEvidence(state.existing, edge) {
			if err := g.PersistEdgeAttributesContext(ctx, state.existing); err != nil {
				return nil, false, err
			}
		}
		return state.existing, false, nil
	}
	if state.count >= basetypes.MaxTypeCandidatesPerProviderSlot {
		if state.weakest == nil || !candidateOutranksEdge(candidate, state.weakest) {
			return nil, false, ErrTypeCandidateLimit
		}
		if err := removeSemanticProvider(ctx, g, state.weakest, provider); err != nil {
			return nil, false, err
		}
	}
	if state.existing != nil {
		changed := mergeSemanticProvider(state.existing, provider)
		changed = mergeTypeCandidateEvidence(state.existing, edge) || changed
		if changed {
			if err := g.PersistEdgeAttributesContext(ctx, state.existing); err != nil {
				return nil, false, err
			}
		}
		return state.existing, false, nil
	}
	if err := g.AddEdgeContext(ctx, edge); err != nil {
		return nil, false, err
	}
	return edge, true, nil
}

// typeCandidateEdge converts one candidate into its canonical persisted relation.
func typeCandidateEdge(candidate basetypes.TypeCandidate, provider, origin string) *basetypes.Edge {
	meta := map[string]any{
		basetypes.MetaTypeCandidateRole: string(candidate.Role), basetypes.MetaTypeEvidence: string(candidate.Evidence.Level),
		basetypes.MetaTypeEvidenceSource: candidate.Evidence.Source, basetypes.MetaSemanticSource: provider,
	}
	if candidate.Raw != "" {
		meta[basetypes.MetaDeclaredType] = candidate.Raw
	}
	if candidate.Annotation != "" {
		meta[basetypes.MetaTypeAnnotationState] = string(candidate.Annotation)
	}
	if candidate.Reason != "" {
		meta[basetypes.MetaTypeDecisionReason] = string(candidate.Reason)
	}
	if candidate.Role == basetypes.TypeCandidateReturn {
		meta[basetypes.MetaReturnPosition] = candidate.ReturnPosition
	}
	return &basetypes.Edge{
		From: candidate.SourceID, To: candidate.Target.ToNodeID(), Kind: basetypes.EdgeTypeCandidate, Origin: origin, Meta: meta,
		TargetModuleClass: candidate.Classification.ModuleClass, ResolutionState: candidate.Classification.State,
		TargetRelation: candidate.Classification.Relation, ResolutionEvidence: candidate.Classification.Evidence, CallBoundaryKind: candidate.Classification.Boundary,
	}
}

// inspectProviderSlot finds a duplicate and the weakest candidate admitted for one provider slot.
func inspectProviderSlot(ctx context.Context, g memstore.ContextStore, candidate *basetypes.Edge, provider string) (providerSlotState, error) {
	edges, err := g.GetOutEdgesContext(ctx, candidate.From)
	if err != nil {
		return providerSlotState{}, err
	}
	wantIdentity := basetypes.EdgeRelationIdentity(candidate)
	state := providerSlotState{}
	for _, edge := range edges {
		if edge == nil || edge.Kind != basetypes.EdgeTypeCandidate || basetypes.EdgeRelationIdentity(edge) != wantIdentity {
			continue
		}
		if edgeHasSemanticProvider(edge, provider) {
			state.count++
			if state.weakest == nil || candidateOutranksEdge(candidateFromEdgeForAdmission(state.weakest), edge) {
				state.weakest = edge
			}
		}
		if edge.To == candidate.To {
			state.existing = edge
		}
	}
	return state, nil
}

// candidateSlotKey returns the provider admission bucket for one candidate.
func candidateSlotKey(candidate basetypes.TypeCandidate) string {
	return fmt.Sprintf("%s\x00%s\x00%d", candidate.SourceID, candidate.Role, candidate.ReturnPosition)
}

// candidateLogicalKey returns the persisted logical identity independent of provider and evidence.
func candidateLogicalKey(candidate basetypes.TypeCandidate) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d", candidate.SourceID, candidate.TargetID(), candidate.Role, candidate.ReturnPosition)
}

// candidateStableKey returns a deterministic tie-break key for equally strong candidates.
func candidateStableKey(candidate basetypes.TypeCandidate) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%s\x00%s\x00%s", candidate.SourceID, candidate.TargetID(), candidate.Role, candidate.ReturnPosition, candidate.Evidence.Level, candidate.Evidence.Source, candidate.Raw)
}
