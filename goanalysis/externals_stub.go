package goanalysis

import (
	"context"
	"go/types"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// claimAndUpgradeStub attempts to claim an existing resolver stub edge from callerID and upgrade it to point to newTarget.
//
// Two-round matching:
//  1. Exact stub match — match against the resolver's canonical stub target via ToNode ID
//  2. Fuzzy/legacy match — match against a canonical unresolved target or legacy UNRS::*.Write pattern
//
// Returns the upgraded edge on success, nil otherwise.
func (e *externalsAttribution) claimAndUpgradeStub(callerID string, importPath string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if edge := e.claimByExactStub(callerID, importPath, obj, newTarget); edge != nil {
		return edge
	}
	if edge := e.claimByLineAndName(callerID, obj, newTarget, line); edge != nil {
		return edge
	}
	return nil
}

// claimByExactStub matches the resolver's exact canonical stub target and upgrades it.
func (e *externalsAttribution) claimByExactStub(callerID string, importPath string, obj types.Object, newTarget string) *basetypes.Edge {
	candidates := stubEdgeTargets(e.repoPrefix, importPath, obj)
	for _, target := range candidates {
		edge := enrich.FindEdgeByTarget(e.g, callerID, target)
		if edge == nil {
			continue
		}
		oldTo := edge.To
		edge.To = newTarget
		e.g.ReindexEdgeContext(e.ctx, edge, oldTo)
		enrich.ConfirmEdgeInStore(e.ctx, e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// claimByLineAndName matches stubs from the caller by line number and trailing name.
func (e *externalsAttribution) claimByLineAndName(callerID string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if line <= 0 {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	expected := wantedEdgeKind(obj)
	for _, edge := range memstore.MustReadOutEdges(context.Background(), e.g, callerID) {
		if edge.Line != line {
			continue
		}
		if expected != "" && edge.Kind != expected {
			continue
		}
		if !isStubTarget(edge.To, edge.Source) {
			continue
		}
		if !stubTargetTrailingNameMatches(edge.To, name) {
			continue
		}
		oldTo := edge.To
		edge.To = newTarget
		e.g.ReindexEdgeContext(e.ctx, edge, oldTo)
		enrich.ConfirmEdgeInStore(e.ctx, e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// wantedEdgeKind returns the expected EdgeKind for obj as determined by goanalysis.
func wantedEdgeKind(obj types.Object) basetypes.EdgeKind {
	if obj == nil {
		return ""
	}
	switch obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName, *types.Var, *types.Const:
		return basetypes.EdgeReferences
	}
	return ""
}

// isCanonicalUnresolvedTarget checks if a target is an unresolved target in canonical ToNode format.
func isCanonicalUnresolvedTarget(target string) bool {
	if !basetypes.IsUnresolvedTarget(target) {
		return false
	}
	return basetypes.ParseUnifiedNodeID(target).Name != ""
}

// isStubTarget checks whether a target ID is a resolver-produced canonical stub target.
func isStubTarget(to, source string) bool {
	if basetypes.IsStdlibSource(source) || basetypes.IsExternalSource(source) {
		return true
	}
	return isCanonicalUnresolvedTarget(to)
}

// stubTargetTrailingNameMatches checks if the stub target's trailing name matches the given name.
// Parses the target ID as a canonical unresolved target for comparison.
func stubTargetTrailingNameMatches(to, name string) bool {
	tn := basetypes.ParseUnifiedNodeID(to)
	if tn.Name == "" {
		return false
	}
	return tn.Name == name
}

// stubEdgeTargets generates the canonical stub target IDs that the resolver would produce.
func stubEdgeTargets(repoPrefix, importPath string, obj types.Object) []string {
	if obj == nil {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	return []string{
		basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: name, PkgName: importPath, IsResolved: true}.ToNodeID(),
	}
}
