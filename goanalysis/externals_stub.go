package goanalysis

import (
	"fmt"
	"go/types"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/pathmatch"
)

// claimAndUpgradeStub attempts to claim an existing canonical unresolved edge from callerID.
// Returns the upgraded edge on success, nil otherwise.
func (e *externalsAttribution) claimAndUpgradeStub(req externalStubClaim) (*basetypes.Edge, error) {
	if e.claimFailures == nil {
		e.claimFailures = make(map[enrich.ClaimFailure]int)
	}
	if req.column == nil {
		e.missingColumns++
	}
	ownerHints := make([]string, 0, 2)
	declarationReceiver := externalReceiverType(req.object)
	if declarationReceiver != "" {
		ownerHints = append(ownerHints, declarationReceiver)
	}
	selectedReceiver := req.receiverType
	if separator := strings.LastIndexByte(selectedReceiver, '.'); separator >= 0 {
		selectedReceiver = selectedReceiver[separator+1:]
	}
	if selectedReceiver != "" && selectedReceiver != declarationReceiver {
		ownerHints = append(ownerHints, selectedReceiver)
	}
	moduleHints := make([]string, 0, 1)
	// Promoted methods may be declared in a different package from the lexical receiver.
	if req.importPath != "" && req.receiverType == "" {
		moduleHints = append(moduleHints, req.importPath)
	}
	failure := enrich.ClaimFailureNoSiteCandidate
	for _, kind := range claimableEdgeKindsForObject(req.object) {
		outcome, err := enrich.ClaimBestStubCandidateDetailed(e.ctx, e.g, enrich.ClaimSpec{
			FromID: req.callerID, Kind: kind, NewTargetID: req.newTarget,
			SourceFile: req.sourceFile, Line: req.line, Column: req.column, ExactSite: true,
			CanonicalNamedStub: true,
			ExpectedKinds:      inferExpectedKindsFromObj(req.object), OwnerHints: ownerHints,
			ReceiverType: req.receiverType, ModuleHints: moduleHints,
		}, e.provider, basetypes.OriginLSPResolved)
		if err != nil {
			return nil, fmt.Errorf("claim external %s stub: %w", kind, err)
		}
		if outcome.Edge != nil {
			e.edgesUpgraded++
			return outcome.Edge, nil
		}
		if outcome.Failure != enrich.ClaimFailureNoSiteCandidate {
			failure = outcome.Failure
		}
	}
	e.claimFailures[failure]++
	return nil, nil
}

type externalStubClaim struct {
	callerID, importPath, newTarget, receiverType, sourceFile string
	object                                                    types.Object
	line                                                      int
	column                                                    *int
}

// claimableEdgeKindsForObject returns parser relations that may represent one go/types use.
func claimableEdgeKindsForObject(obj types.Object) []basetypes.EdgeKind {
	switch obj.(type) {
	case *types.Func:
		return []basetypes.EdgeKind{basetypes.EdgeCalls}
	case *types.TypeName:
		return []basetypes.EdgeKind{
			basetypes.EdgeReferences,
			basetypes.EdgeInstantiates,
			basetypes.EdgeTypedAs,
			basetypes.EdgeReturns,
			basetypes.EdgeComposes,
			basetypes.EdgeExtends,
		}
	case *types.Var, *types.Const:
		return []basetypes.EdgeKind{basetypes.EdgeReads, basetypes.EdgeWrites, basetypes.EdgeReferences}
	default:
		return nil
	}
}

func externalReceiverType(obj types.Object) string {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Signature() == nil || fn.Signature().Recv() == nil {
		return ""
	}
	return receiverTypeName(fn.Signature().Recv().Type())
}

// isCanonicalUnresolvedTarget checks if a target is an unresolved target in canonical ToNode format.
func isCanonicalUnresolvedTarget(target string) bool {
	if !basetypes.IsUnresolvedTarget(target) {
		return false
	}
	return pathmatch.NodeInfoFromID(target, basetypes.ModuleUnknown).Name != ""
}

// stubTargetTrailingNameMatches checks if the stub target's trailing name matches the given name.
// Parses the target ID as a canonical unresolved target for comparison.
func stubTargetTrailingNameMatches(to, name string) bool {
	targetInfo := pathmatch.NodeInfoFromID(to, basetypes.ModuleUnknown)
	if targetInfo.Name == "" {
		return false
	}
	return targetInfo.Name == name
}
