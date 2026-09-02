package enrich

import (
	"context"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/pathmatch"
)

// ClaimSpec describes a reusable stub claim request.
type ClaimSpec struct {
	FromID            string
	Kind              basetypes.EdgeKind
	NewTargetID       string
	Line              int
	ExpectedKinds     []basetypes.NodeKind
	OwnerHints        []string
	ModuleHints       []string
	TargetModuleClass basetypes.ModuleClass
}

// ClaimBestStubCandidate claims a stub edge with the "unique highest score confirmation" strategy.
// If a unique highest-score candidate exists, its target is upgraded to a real node and the edge is returned; otherwise nil.
func ClaimBestStubCandidate(ctx context.Context, g memstore.ContextStore, spec ClaimSpec) *basetypes.Edge {
	if g == nil || spec.FromID == "" || spec.NewTargetID == "" {
		return nil
	}
	targetInfo := pathmatch.NodeInfoFromID(spec.NewTargetID, spec.TargetModuleClass)
	wantName := targetInfo.Name
	if wantName == "" {
		return nil
	}
	var best *basetypes.Edge
	bestScore := -1
	ambiguous := false
	edges, err := memstore.ReadOutEdgesStrict(ctx, g, spec.FromID)
	if err != nil {
		return nil
	}
	for _, edge := range edges {
		if edge == nil || edge.Kind != spec.Kind || !isStubTarget(edge) {
			continue
		}
		score, ok := scoreClaimCandidate(edge, spec, targetInfo)
		if !ok {
			continue
		}
		if score > bestScore {
			best = edge
			bestScore = score
			ambiguous = false
			continue
		}
		if score == bestScore {
			ambiguous = true
		}
	}
	if best == nil || ambiguous {
		return nil
	}
	// If the best edge already points to the correct target, upgrade confidence instead of skipping
	if best.To == spec.NewTargetID {
		best.Origin = basetypes.OriginLSPResolved
		return best
	}
	oldKey := basetypes.EdgeKeyOf(best)
	best.To = spec.NewTargetID
	if err := g.ReindexEdgeByKeyContext(ctx, oldKey, best); err != nil {
		return nil
	}
	return best
}

func scoreClaimCandidate(edge *basetypes.Edge, spec ClaimSpec, targetInfo pathmatch.NodeInfo) (int, bool) {
	candidateInfo := pathmatch.NodeInfoFromID(edge.To, edge.TargetModuleClass)
	if !pathmatch.SameName(candidateInfo, targetInfo) {
		return 0, false
	}

	score := 10
	if spec.Line > 0 {
		if edge.Line == spec.Line {
			score += 8
		} else if abs(edge.Line-spec.Line) <= 1 {
			score += 3
		} else {
			return 0, false
		}
	}
	if matchesAnyHint(candidateInfo.Owner, spec.OwnerHints) || matchesAnyHint(candidateInfo.ID, spec.OwnerHints) {
		score += 4
	}
	if matchesAnyHint(candidateInfo.Module, spec.ModuleHints) || matchesAnyHint(candidateInfo.ID, spec.ModuleHints) {
		score += 2
	}
	kindMatch := pathmatch.CompareKinds(candidateInfo.Kind, targetInfo.Kind)
	if kindMatch == pathmatch.MatchExact || hasExpectedKindHint(targetInfo.Kind, spec.ExpectedKinds) {
		score += 3
	} else if kindMatch == pathmatch.MatchFamily {
		score++
	}
	if pathmatch.CompareModuleClasses(candidateInfo.ModuleClass, targetInfo.ModuleClass) == pathmatch.MatchExact {
		score += 2
	}
	return score, true
}

func hasExpectedKindHint(targetKind basetypes.NodeKind, expectedKinds []basetypes.NodeKind) bool {
	if len(expectedKinds) == 0 {
		return false
	}
	if targetKind == "" {
		return false
	}
	for _, k := range expectedKinds {
		if targetKind == k {
			return true
		}
	}
	return false
}

func matchesAnyHint(target string, hints []string) bool {
	if len(hints) == 0 {
		return false
	}
	for _, hint := range hints {
		hint = strings.TrimSpace(hint)
		if hint == "" {
			continue
		}
		if strings.Contains(target, hint) {
			return true
		}
	}
	return false
}

func isStubTarget(edge *basetypes.Edge) bool {
	if edge == nil {
		return false
	}
	if basetypes.IsUnresolvedTarget(edge.To) {
		return true
	}
	return basetypes.IsExternalEdge(edge)
}
