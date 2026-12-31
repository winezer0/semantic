package enrich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/modelutils/edgevalidation"
	"github.com/winezer0/parser/modelutils/graphcopy"
)

// ErrTypeCandidateLimit reports that one provider slot reached its persisted candidate bound.
var ErrTypeCandidateLimit = errors.New("type candidate provider slot limit reached")

// TypeCandidateBatchResult reports deterministic candidate admission.
type TypeCandidateBatchResult struct {
	Edges    []*basetypes.Edge
	Added    int
	Existing int
	Rejected int
	Capacity []basetypes.TypeCandidateCapacityFact
}

type providerSlotState struct {
	existing *basetypes.Edge
	weakest  *basetypes.Edge
	count    int
}

// AddTypeCandidates validates, sorts, deduplicates, and persists one provider candidate batch.
func AddTypeCandidates(ctx context.Context, g memstore.ContextStore, candidates []basetypes.TypeCandidate, provider, origin string) (TypeCandidateBatchResult, error) {
	if g == nil {
		return TypeCandidateBatchResult{}, fmt.Errorf("type candidate store is nil")
	}
	if provider == "" || origin == "" {
		return TypeCandidateBatchResult{}, fmt.Errorf("type candidate requires provider and origin")
	}
	ordered := append([]basetypes.TypeCandidate(nil), candidates...)
	for _, candidate := range ordered {
		if err := basetypes.ValidateTypeCandidate(candidate); err != nil {
			return TypeCandidateBatchResult{}, err
		}
	}
	if err := validateCandidateEndpoints(ctx, g, ordered); err != nil {
		return TypeCandidateBatchResult{}, err
	}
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
	capacityInputs, err := collectCapacityInputs(ctx, g, ordered, provider)
	if err != nil {
		return TypeCandidateBatchResult{}, err
	}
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
	for _, input := range capacityInputs {
		fact, err := persistTypeCandidateCapacity(ctx, g, input.candidate, provider, input.originalCount)
		if err != nil {
			return TypeCandidateBatchResult{}, err
		}
		result.Capacity = append(result.Capacity, fact)
	}
	return result, nil
}

// validateCandidateEndpoints checks the graph-backed types before any candidate changes are persisted.
func validateCandidateEndpoints(ctx context.Context, g memstore.ContextStore, candidates []basetypes.TypeCandidate) error {
	if len(candidates) == 0 {
		return nil
	}
	ids := make([]string, 0, len(candidates)*2)
	for _, candidate := range candidates {
		ids = append(ids, candidate.SourceID)
		if candidate.Target.IsResolved {
			ids = append(ids, candidate.TargetID())
		}
	}
	nodes, err := g.GetNodesByIDsContext(ctx, ids)
	if err != nil {
		return fmt.Errorf("read type candidate endpoints: %w", err)
	}
	for _, candidate := range candidates {
		if err := validateCandidateEndpoint(candidate, nodes); err != nil {
			return err
		}
	}
	return nil
}

// validateCandidateEndpoint verifies matched persisted endpoints or the structured unresolved target.
func validateCandidateEndpoint(candidate basetypes.TypeCandidate, nodes map[string]*basetypes.Node) error {
	source := nodes[candidate.SourceID]
	if source == nil {
		return fmt.Errorf("type candidate source %q does not exist", candidate.SourceID)
	}
	targetID := candidate.TargetID()
	if candidate.Target.IsResolved {
		target := nodes[targetID]
		if target == nil {
			return fmt.Errorf("type candidate target %q does not exist", targetID)
		}
		if target.Kind != candidate.Target.NodeKind {
			return fmt.Errorf("type candidate target %q has kind %q, want %q", targetID, target.Kind, candidate.Target.NodeKind)
		}
	} else if candidate.Target.ID != "" && targetID != candidate.Target.InitToNodeID() {
		return fmt.Errorf("type candidate unresolved target %q disagrees with its identity fields", targetID)
	}
	edge := basetypes.Edge{From: candidate.SourceID, To: targetID, Kind: basetypes.EdgeTypeCandidate}
	return edgevalidation.ValidateEndpointKinds(&edge, source.Kind, candidate.Target.NodeKind)
}

type capacityInput struct {
	candidate     basetypes.TypeCandidate
	originalCount int
}

func collectCapacityInputs(ctx context.Context, g memstore.ContextStore, candidates []basetypes.TypeCandidate, provider string) ([]capacityInput, error) {
	grouped := make(map[string][]basetypes.TypeCandidate)
	for _, candidate := range candidates {
		grouped[candidateSlotKey(candidate)] = append(grouped[candidateSlotKey(candidate)], candidate)
	}
	keys := make([]string, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]capacityInput, 0, len(keys))
	for _, key := range keys {
		items := grouped[key]
		if len(items) == 0 {
			continue
		}
		existing, err := providerSlotIdentities(ctx, g, items[0], provider)
		if err != nil {
			return nil, err
		}
		proposed := make(map[string]struct{})
		for _, candidate := range items {
			proposed[candidateLogicalKey(candidate)] = struct{}{}
		}
		original := len(existing)
		for identity := range proposed {
			if _, ok := existing[identity]; !ok {
				original++
			}
		}
		result = append(result, capacityInput{candidate: items[0], originalCount: original})
	}
	return result, nil
}

func providerSlotIdentities(ctx context.Context, g memstore.ContextStore, candidate basetypes.TypeCandidate, provider string) (map[string]struct{}, error) {
	edges, err := g.GetOutEdgesContext(ctx, candidate.SourceID)
	if err != nil {
		return nil, err
	}
	want := basetypes.EdgeRelationIdentity(typeCandidateEdge(candidate, provider, "capacity"))
	result := make(map[string]struct{})
	for _, edge := range edges {
		if edge == nil || edge.Kind != basetypes.EdgeTypeCandidate || basetypes.EdgeRelationIdentity(edge) != want || !edgeHasSemanticProvider(edge, provider) {
			continue
		}
		result[fmt.Sprintf("%s\x00%s\x00%s\x00%d", edge.From, edge.To, candidate.Role, candidate.ReturnPosition)] = struct{}{}
	}
	return result, nil
}

func persistTypeCandidateCapacity(ctx context.Context, g memstore.ContextStore, candidate basetypes.TypeCandidate, provider string, originalCount int) (basetypes.TypeCandidateCapacityFact, error) {
	state, err := inspectProviderSlot(ctx, g, typeCandidateEdge(candidate, provider, "capacity"), provider)
	if err != nil {
		return basetypes.TypeCandidateCapacityFact{}, err
	}
	fact := basetypes.TypeCandidateCapacityFact{Provider: provider, Role: candidate.Role, ReturnPosition: candidate.ReturnPosition, OriginalCount: originalCount, RetainedCount: state.count, Overflowed: originalCount > state.count}
	if err := basetypes.ValidateTypeCandidateCapacityFact(fact); err != nil {
		return basetypes.TypeCandidateCapacityFact{}, err
	}
	node, err := g.GetNodeContext(ctx, candidate.SourceID)
	if err != nil || node == nil {
		return basetypes.TypeCandidateCapacityFact{}, err
	}
	cloned := *node
	cloned.Meta = graphcopy.CloneMeta(node.Meta)
	if cloned.Meta == nil {
		cloned.Meta = make(map[string]any)
	}
	facts, err := decodeCapacityFacts(cloned.Meta[basetypes.MetaTypeCandidateCapacity])
	if err != nil {
		return basetypes.TypeCandidateCapacityFact{}, err
	}
	replaced := false
	for index := range facts {
		if facts[index].Provider == provider && facts[index].Role == candidate.Role && facts[index].ReturnPosition == candidate.ReturnPosition {
			facts[index] = fact
			replaced = true
			break
		}
	}
	if !replaced {
		facts = append(facts, fact)
	}
	cloned.Meta[basetypes.MetaTypeCandidateCapacity] = facts
	if err := g.AddNodeContext(ctx, &cloned); err != nil {
		return basetypes.TypeCandidateCapacityFact{}, err
	}
	return fact, nil
}

func decodeCapacityFacts(raw any) ([]basetypes.TypeCandidateCapacityFact, error) {
	if raw == nil {
		return nil, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var facts []basetypes.TypeCandidateCapacityFact
	if err := json.Unmarshal(data, &facts); err != nil {
		return nil, err
	}
	for _, fact := range facts {
		if err := basetypes.ValidateTypeCandidateCapacityFact(fact); err != nil {
			return nil, err
		}
	}
	return facts, nil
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
	if provider == "" || origin == "" {
		return nil, false, fmt.Errorf("type candidate requires provider and origin")
	}
	edge := typeCandidateEdge(candidate, provider, origin)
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
		From: candidate.SourceID, To: candidate.TargetID(), Kind: basetypes.EdgeTypeCandidate, Origin: origin, Meta: meta,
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
