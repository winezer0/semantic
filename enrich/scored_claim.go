package enrich

import (
	"context"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// ClaimSpec describes a reusable stub claim request.
type ClaimSpec struct {
	FromID        string
	Kind          basetypes.EdgeKind
	NewTargetID   string
	Line          int
	ExpectedKinds []basetypes.NodeKind
	OwnerHints    []string
	ModuleHints   []string
}

// ClaimBestStubCandidate claims a stub edge with the "unique highest score confirmation" strategy.
// If a unique highest-score candidate exists, its target is upgraded to a real node and the edge is returned; otherwise nil.
func ClaimBestStubCandidate(ctx context.Context, g memstore.ContextStore, spec ClaimSpec) *basetypes.Edge {
	if g == nil || spec.FromID == "" || spec.NewTargetID == "" {
		return nil
	}
	wantName := trailingSymbolName(spec.NewTargetID)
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
		if edge == nil || edge.Kind != spec.Kind || !isStubTarget(edge.To, edge.Source) {
			continue
		}
		score, ok := scoreClaimCandidate(edge, spec, wantName)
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
		best.Confidence = 1.0
		best.ConfidenceLabel = basetypes.ConfLabelExtracted
		return best
	}
	oldKey := basetypes.EdgeKeyOf(best)
	best.To = spec.NewTargetID
	if err := g.ReindexEdgeByKeyContext(ctx, oldKey, best); err != nil {
		return nil
	}
	return best
}

func scoreClaimCandidate(edge *basetypes.Edge, spec ClaimSpec, wantName string) (int, bool) {
	gotName := trailingSymbolName(edge.To)
	if gotName == "" || gotName != wantName {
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
	if matchesAnyHint(edge.To, spec.OwnerHints) {
		score += 4
	}
	if matchesAnyHint(edge.To, spec.ModuleHints) {
		score += 2
	}
	if hasExpectedKindHint(spec.NewTargetID, spec.ExpectedKinds) {
		score += 3
	}
	return score, true
}

func hasExpectedKindHint(targetID string, expectedKinds []basetypes.NodeKind) bool {
	if len(expectedKinds) == 0 {
		return false
	}
	tn := basetypes.ParseUnifiedNodeID(targetID)
	if tn.NodeKind == "" {
		return false
	}
	for _, k := range expectedKinds {
		if tn.NodeKind == k {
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

func isStubTarget(to, source string) bool {
	if basetypes.IsUnresolvedTarget(to) {
		return true
	}
	return basetypes.IsExternalSource(source)
}

func trailingSymbolName(id string) string {
	tn := basetypes.ParseUnifiedNodeID(id)
	return tn.Name
}
