package enrich

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/pathmatch"
)

// ClaimSpec describes a reusable stub claim request.
type ClaimSpec struct {
	FromID             string
	Kind               basetypes.EdgeKind
	NewTargetID        string
	SourceFile         string
	Line               int
	Column             *int
	ExactSite          bool
	CanonicalNamedStub bool
	ExpectedKinds      []basetypes.NodeKind
	OwnerHints         []string
	ReceiverType       string
	ModuleHints        []string
	TargetModuleClass  basetypes.ModuleClass
}

// ClaimFailure identifies why a semantic claim did not replace a stub.
type ClaimFailure string

const (
	ClaimFailureNone             ClaimFailure = ""
	ClaimFailureInvalidRequest   ClaimFailure = "invalid_request"
	ClaimFailureMissingLine      ClaimFailure = "missing_line"
	ClaimFailureNoSiteCandidate  ClaimFailure = "no_site_candidate"
	ClaimFailureAmbiguousSite    ClaimFailure = "ambiguous_site"
	ClaimFailureReceiverConflict ClaimFailure = "receiver_conflict"
	ClaimFailureOwnerConflict    ClaimFailure = "owner_conflict"
	ClaimFailureModuleConflict   ClaimFailure = "module_conflict"
	ClaimFailureSymbolConflict   ClaimFailure = "symbol_conflict"
)

// ClaimOutcome reports a claimed edge or the stable reason it was retained.
type ClaimOutcome struct {
	Edge    *basetypes.Edge
	Failure ClaimFailure
}

// ClaimBestStubCandidate atomically replaces and confirms the unique highest-scoring stub candidate.
func ClaimBestStubCandidate(ctx context.Context, g memstore.ContextStore, spec ClaimSpec, provider, origin string) (*basetypes.Edge, error) {
	outcome, err := ClaimBestStubCandidateDetailed(ctx, g, spec, provider, origin)
	return outcome.Edge, err
}

// ClaimBestStubCandidateDetailed claims a stub and reports a stable rejection reason.
func ClaimBestStubCandidateDetailed(ctx context.Context, g memstore.ContextStore, spec ClaimSpec, provider, origin string) (ClaimOutcome, error) {
	if g == nil || spec.FromID == "" || spec.NewTargetID == "" {
		return ClaimOutcome{Failure: ClaimFailureInvalidRequest}, nil
	}
	targetInfo, err := claimTargetInfo(ctx, g, spec)
	if err != nil {
		return ClaimOutcome{}, err
	}
	if targetInfo.Name == "" {
		return ClaimOutcome{Failure: ClaimFailureInvalidRequest}, nil
	}
	edges, err := memstore.ReadOutEdgesStrict(ctx, g, spec.FromID)
	if err != nil {
		return ClaimOutcome{}, err
	}
	candidates, err := readClaimCandidates(ctx, g, edges, spec)
	if err != nil {
		return ClaimOutcome{}, err
	}
	if spec.ExactSite {
		return claimExactSiteCandidateDetailed(ctx, g, candidates, spec, provider, origin, targetInfo)
	}
	edge, err := claimScoredCandidate(ctx, g, candidates, spec, provider, origin, targetInfo)
	if err != nil || edge != nil {
		return ClaimOutcome{Edge: edge}, err
	}
	return ClaimOutcome{Failure: ClaimFailureSymbolConflict}, nil
}

// claimTargetInfo reads the graph node before falling back to legacy identity fields.
func claimTargetInfo(ctx context.Context, g memstore.ContextStore, spec ClaimSpec) (pathmatch.NodeInfo, error) {
	info, err := ReadTargetNodeInfo(ctx, g, spec.NewTargetID, spec.TargetModuleClass)
	if err != nil {
		return pathmatch.NodeInfo{}, err
	}
	if spec.TargetModuleClass != basetypes.ModuleUnknown {
		info.ModuleClass = spec.TargetModuleClass
	}
	return info, nil
}

type claimCandidate struct {
	edge *basetypes.Edge
	info pathmatch.NodeInfo
}

// readClaimCandidates resolves persisted destinations once, before comparing candidate facts.
func readClaimCandidates(ctx context.Context, g memstore.ContextStore, edges []*basetypes.Edge, spec ClaimSpec) ([]claimCandidate, error) {
	var candidates []claimCandidate
	loaded := make(map[string]pathmatch.NodeInfo)
	for _, edge := range edges {
		if !isStubTarget(edge) || edge.Kind != spec.Kind || (spec.ExactSite && !exactSiteCompatible(edge, spec, false)) ||
			(!spec.ExactSite && spec.Line > 0 && abs(edge.Line-spec.Line) > 1) {
			continue
		}
		info := pathmatch.NodeInfoFromEdgeTarget(edge)
		if !edge.HasUnresolvedTarget() {
			var err error
			var known bool
			info, known = loaded[edge.To]
			if !known {
				info, err = ReadTargetNodeInfo(ctx, g, edge.To, edge.TargetModuleClass)
				if err != nil {
					return nil, err
				}
				loaded[edge.To] = info
			}
		}
		if spec.CanonicalNamedStub && info.Name == "" {
			continue
		}
		candidates = append(candidates, claimCandidate{edge: edge, info: info})
	}
	return candidates, nil
}

func claimExactSiteCandidateDetailed(ctx context.Context, g memstore.ContextStore, candidates []claimCandidate, spec ClaimSpec, provider, origin string, targetInfo pathmatch.NodeInfo) (ClaimOutcome, error) {
	if spec.Line <= 0 {
		return ClaimOutcome{Failure: ClaimFailureMissingLine}, nil
	}
	if spec.Column != nil {
		best, matched, ambiguous := bestExactSiteCandidate(candidates, spec, targetInfo, true)
		if matched && ambiguous {
			return ClaimOutcome{Failure: ClaimFailureAmbiguousSite}, nil
		}
		if matched {
			edge, err := ReplaceAndConfirmEdge(ctx, g, best, spec.NewTargetID, provider, origin)
			return ClaimOutcome{Edge: edge}, err
		}
	}
	best, matched, ambiguous := bestExactSiteCandidate(candidates, spec, targetInfo, false)
	if matched && ambiguous {
		return ClaimOutcome{Failure: ClaimFailureAmbiguousSite}, nil
	}
	if matched {
		edge, err := ReplaceAndConfirmEdge(ctx, g, best, spec.NewTargetID, provider, origin)
		return ClaimOutcome{Edge: edge}, err
	}
	return ClaimOutcome{Failure: exactClaimFailure(candidates, spec, targetInfo)}, nil
}

func exactClaimFailure(candidates []claimCandidate, spec ClaimSpec, targetInfo pathmatch.NodeInfo) ClaimFailure {
	failure := ClaimFailureNoSiteCandidate
	for _, candidate := range candidates {
		edge, info := candidate.edge, candidate.info
		failure = ClaimFailureSymbolConflict
		if info.Owner != "" && len(spec.OwnerHints) > 0 && !matchesAnyHint(info.Owner, spec.OwnerHints) {
			failure = ClaimFailureOwnerConflict
			continue
		}
		if info.Module != "" && len(spec.ModuleHints) > 0 && !matchesAnyHint(info.Module, spec.ModuleHints) {
			failure = ClaimFailureModuleConflict
			continue
		}
		receiver, _ := edge.Meta[basetypes.MetaReceiverType].(string)
		if receiver != "" && spec.ReceiverType != "" && receiver != spec.ReceiverType {
			return ClaimFailureReceiverConflict
		}
		if _, ok := scoreClaimCandidate(candidate, spec, targetInfo); ok {
			return ClaimFailureNone
		}
	}
	return failure
}

func claimScoredCandidate(ctx context.Context, g memstore.ContextStore, candidates []claimCandidate, spec ClaimSpec, provider, origin string, targetInfo pathmatch.NodeInfo) (*basetypes.Edge, error) {
	var best *basetypes.Edge
	bestScore := -1
	ambiguous := false
	for _, candidate := range candidates {
		edge := candidate.edge
		score, ok := scoreClaimCandidate(candidate, spec, targetInfo)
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
		return nil, nil
	}
	return ReplaceAndConfirmEdge(ctx, g, best, spec.NewTargetID, provider, origin)
}

func bestExactSiteCandidate(candidates []claimCandidate, spec ClaimSpec, targetInfo pathmatch.NodeInfo, requireColumn bool) (*basetypes.Edge, bool, bool) {
	var best *basetypes.Edge
	bestScore := -1
	ambiguous := false
	matched := false
	for _, candidate := range candidates {
		edge := candidate.edge
		if !exactSiteCompatible(edge, spec, requireColumn) {
			continue
		}
		if !exactClaimHintsCompatible(candidate, spec) {
			continue
		}
		score, ok := scoreClaimCandidate(candidate, spec, targetInfo)
		if !ok {
			continue
		}
		matched = true
		if score > bestScore {
			best, bestScore, ambiguous = edge, score, false
		} else if score == bestScore {
			ambiguous = true
		}
	}
	return best, matched, ambiguous
}

func exactClaimHintsCompatible(candidate claimCandidate, spec ClaimSpec) bool {
	edge, info := candidate.edge, candidate.info
	if info.Owner != "" && len(spec.OwnerHints) > 0 && !matchesAnyHint(info.Owner, spec.OwnerHints) {
		return false
	}
	if info.Module != "" && len(spec.ModuleHints) > 0 && !matchesAnyHint(info.Module, spec.ModuleHints) {
		return false
	}
	receiver, _ := edge.Meta[basetypes.MetaReceiverType].(string)
	return receiver == "" || spec.ReceiverType == "" || receiver == spec.ReceiverType
}

func exactSiteCompatible(edge *basetypes.Edge, spec ClaimSpec, requireColumn bool) bool {
	if edge == nil || edge.Line != spec.Line {
		return false
	}
	if spec.SourceFile != "" && edge.SourceFile != "" && !sameClaimFile(spec.SourceFile, edge.SourceFile) {
		return false
	}
	return !requireColumn || spec.Column != nil && edge.SourceCol == *spec.Column
}

func sameClaimFile(left, right string) bool {
	left = filepath.ToSlash(filepath.Clean(left))
	right = filepath.ToSlash(filepath.Clean(right))
	return left == right || strings.TrimPrefix(left, "./") == strings.TrimPrefix(right, "./")
}

func scoreClaimCandidate(candidate claimCandidate, spec ClaimSpec, targetInfo pathmatch.NodeInfo) (int, bool) {
	edge, candidateInfo := candidate.edge, candidate.info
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
	if edge.HasUnresolvedTarget() {
		return true
	}
	return basetypes.IsExternalEdge(edge)
}
