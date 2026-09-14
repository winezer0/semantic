package enrich

import (
	"context"
	"fmt"
	"sort"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// edgeHasSemanticProvider reports whether an edge already carries one provider's evidence.
func edgeHasSemanticProvider(edge *basetypes.Edge, provider string) bool {
	if edge == nil || edge.Meta == nil {
		return false
	}
	if value, _ := edge.Meta[basetypes.MetaSemanticSource].(string); value == provider {
		return true
	}
	for _, value := range semanticProviders(edge.Meta[basetypes.MetaSemanticSources]) {
		if value == provider {
			return true
		}
	}
	return false
}

// removeSemanticProvider removes one provider attribution and deletes an unsupported logical edge exactly.
func removeSemanticProvider(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, provider string) error {
	providers := edgeSemanticProviders(edge)
	remaining := providers[:0]
	for _, value := range providers {
		if value != provider {
			remaining = append(remaining, value)
		}
	}
	if len(remaining) == 0 {
		removed, err := g.RemoveEdgesByKeyContext(ctx, []basetypes.EdgeKey{basetypes.EdgeKeyOf(edge)})
		if err != nil {
			return err
		}
		if removed != 1 {
			return fmt.Errorf("remove type candidate edge: removed %d edges, want 1", removed)
		}
		return nil
	}
	setSemanticProviders(edge, remaining)
	return g.PersistEdgeAttributesContext(ctx, edge)
}

// mergeSemanticProvider adds a provider to the canonical sorted provenance set.
func mergeSemanticProvider(edge *basetypes.Edge, provider string) bool {
	previous := edgeSemanticProviders(edge)
	providers := append(append([]string(nil), previous...), provider)
	sort.Strings(providers)
	providers = compactStrings(providers)
	if len(providers) == 0 {
		return false
	}
	setSemanticProviders(edge, providers)
	return !equalStrings(previous, providers)
}

// edgeSemanticProviders returns the canonical provider set for one edge.
func edgeSemanticProviders(edge *basetypes.Edge) []string {
	providers := semanticProviders(edge.Meta[basetypes.MetaSemanticSources])
	if primary, _ := edge.Meta[basetypes.MetaSemanticSource].(string); primary != "" {
		providers = append(providers, primary)
	}
	sort.Strings(providers)
	return append([]string(nil), compactStrings(providers)...)
}

// setSemanticProviders stores a non-empty canonical provider set.
func setSemanticProviders(edge *basetypes.Edge, providers []string) {
	edge.Meta[basetypes.MetaSemanticSource] = providers[0]
	if len(providers) == 1 {
		delete(edge.Meta, basetypes.MetaSemanticSources)
		return
	}
	edge.Meta[basetypes.MetaSemanticSources] = append([]string(nil), providers...)
}

// mergeTypeCandidateEvidence upgrades a duplicate edge to its strongest evidence deterministically.
func mergeTypeCandidateEvidence(existing, incoming *basetypes.Edge) bool {
	existingCandidate := candidateEvidenceFromEdge(existing)
	incomingCandidate := candidateEvidenceFromEdge(incoming)
	existingPriority := basetypes.TypeCandidatePriority(existingCandidate)
	incomingPriority := basetypes.TypeCandidatePriority(incomingCandidate)
	stronger := existingCandidate.Evidence.Source == "" || incomingPriority > existingPriority || incomingPriority == existingPriority && incomingCandidate.Evidence.Source < existingCandidate.Evidence.Source
	if !stronger {
		changed := mergeTypeCandidateClassification(existing, incoming, false)
		return mergeTypeCandidateOrigin(existing, incoming) || changed
	}
	for _, key := range []string{
		basetypes.MetaTypeEvidence, basetypes.MetaTypeEvidenceSource, basetypes.MetaDeclaredType,
		basetypes.MetaTypeAnnotationState, basetypes.MetaTypeDecisionReason,
	} {
		if value, ok := incoming.Meta[key]; ok {
			existing.Meta[key] = value
		} else {
			delete(existing.Meta, key)
		}
	}
	mergeTypeCandidateClassification(existing, incoming, true)
	mergeTypeCandidateOrigin(existing, incoming)
	return true
}

// mergeTypeCandidateClassification preserves resolution evidence and upgrades structured fields with stronger evidence.
func mergeTypeCandidateClassification(existing, incoming *basetypes.Edge, replace bool) bool {
	changed := false
	if replace {
		changed = existing.TargetModuleClass != incoming.TargetModuleClass || existing.ResolutionState != incoming.ResolutionState ||
			existing.TargetRelation != incoming.TargetRelation || existing.CallBoundaryKind != incoming.CallBoundaryKind
		existing.TargetModuleClass = incoming.TargetModuleClass
		existing.ResolutionState = incoming.ResolutionState
		existing.TargetRelation = incoming.TargetRelation
		existing.CallBoundaryKind = incoming.CallBoundaryKind
	} else {
		if existing.TargetModuleClass == basetypes.ModuleUnknown && incoming.TargetModuleClass != basetypes.ModuleUnknown {
			existing.TargetModuleClass = incoming.TargetModuleClass
			changed = true
		}
		if existing.ResolutionState == basetypes.ResolutionUnspecified && incoming.ResolutionState != basetypes.ResolutionUnspecified {
			existing.ResolutionState = incoming.ResolutionState
			changed = true
		}
		if existing.TargetRelation == basetypes.RelationUnknown && incoming.TargetRelation != basetypes.RelationUnknown {
			existing.TargetRelation = incoming.TargetRelation
			changed = true
		}
	}
	mergedEvidence := existing.ResolutionEvidence | incoming.ResolutionEvidence
	if mergedEvidence != existing.ResolutionEvidence {
		existing.ResolutionEvidence = mergedEvidence
		changed = true
	}
	return changed
}

// candidateEvidenceFromEdge adapts persisted evidence for canonical priority comparison.
func candidateEvidenceFromEdge(edge *basetypes.Edge) basetypes.TypeCandidate {
	level, _ := edge.Meta[basetypes.MetaTypeEvidence].(string)
	source, _ := edge.Meta[basetypes.MetaTypeEvidenceSource].(string)
	return basetypes.TypeCandidate{Evidence: basetypes.TypeEvidence{Level: basetypes.TypeEvidenceLevel(level), Source: source}}
}

// candidateFromEdgeForAdmission reconstructs fields that determine bounded admission order.
func candidateFromEdgeForAdmission(edge *basetypes.Edge) basetypes.TypeCandidate {
	candidate := candidateEvidenceFromEdge(edge)
	candidate.SourceID = edge.From
	candidate.Target = basetypes.ToNodeFromID(edge.To)
	candidate.Target.ID = edge.To
	candidate.Role = basetypes.TypeCandidateRole(metaStringValue(edge.Meta, basetypes.MetaTypeCandidateRole))
	candidate.ReturnPosition = metaIntValue(edge.Meta, basetypes.MetaReturnPosition)
	candidate.Raw = metaStringValue(edge.Meta, basetypes.MetaDeclaredType)
	return candidate
}

// candidateOutranksEdge reports whether a new candidate sorts ahead of an existing edge.
func candidateOutranksEdge(candidate basetypes.TypeCandidate, edge *basetypes.Edge) bool {
	existing := candidateFromEdgeForAdmission(edge)
	candidatePriority := basetypes.TypeCandidatePriority(candidate)
	existingPriority := basetypes.TypeCandidatePriority(existing)
	if candidatePriority != existingPriority {
		return candidatePriority > existingPriority
	}
	return candidateStableKey(candidate) < candidateStableKey(existing)
}

// metaStringValue reads a string metadata value.
func metaStringValue(meta map[string]any, key string) string {
	value, _ := meta[key].(string)
	return value
}

// metaIntValue reads integer metadata after memory or JSON-backed storage.
func metaIntValue(meta map[string]any, key string) int {
	switch value := meta[key].(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

// mergeTypeCandidateOrigin keeps the strongest origin independently from candidate evidence metadata.
func mergeTypeCandidateOrigin(existing, incoming *basetypes.Edge) bool {
	if basetypes.OriginScore(incoming.Origin) <= basetypes.OriginScore(existing.Origin) {
		return false
	}
	existing.Origin = incoming.Origin
	return true
}

// semanticProviders normalizes provider metadata loaded from memory or JSON storage.
func semanticProviders(value any) []string {
	switch values := value.(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			if provider, ok := value.(string); ok && provider != "" {
				result = append(result, provider)
			}
		}
		return result
	default:
		return nil
	}
}

// compactStrings removes empty and duplicate values from a sorted string slice.
func compactStrings(values []string) []string {
	result := values[:0]
	for _, value := range values {
		if value == "" || len(result) > 0 && result[len(result)-1] == value {
			continue
		}
		result = append(result, value)
	}
	return result
}

// equalStrings reports exact ordered equality for canonical provider slices.
func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
