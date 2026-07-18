package goanalysis

import (
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// claimAndUpgradeStub ?????callerID ????????stub ??????????????????????????????????
//
// ????????
//  1. ??? stub ???????????resolver stub ??canonical ?? ToNode??
//  2. ????????????? canonical unresolved target????????legacy UNRS::*.Write ??????
//
// ????????????????????? nil??
func (e *externalsAttribution) claimAndUpgradeStub(callerID string, importPath string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if edge := e.claimByExactStub(callerID, importPath, obj, newTarget); edge != nil {
		return edge
	}
	if edge := e.claimByLineAndName(callerID, obj, newTarget, line); edge != nil {
		return edge
	}
	return nil
}

// claimByExactStub ????????resolver ??? canonical stub ?????
func (e *externalsAttribution) claimByExactStub(callerID string, importPath string, obj types.Object, newTarget string) *basetypes.Edge {
	candidates := stubEdgeTargets(e.repoPrefix, importPath, obj)
	for _, target := range candidates {
		edge := enrich.FindEdgeByTarget(e.g, callerID, target)
		if edge == nil {
			continue
		}
		oldTo := edge.To
		edge.To = newTarget
		e.g.ReindexEdge(edge, oldTo)
		enrich.ConfirmEdgeInStore(e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// claimByLineAndName ??? caller ????????????????????????????
func (e *externalsAttribution) claimByLineAndName(callerID string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if line <= 0 {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	expected := wantedEdgeKind(obj)
	for _, edge := range e.g.GetOutEdges(callerID) {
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
		e.g.ReindexEdge(edge, oldTo)
		enrich.ConfirmEdgeInStore(e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// wantedEdgeKind ??? goanalysis ??obj ????????EdgeKind???????????????????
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

// isCanonicalUnresolvedTarget ?? unresolved target ??? canonical ToNode ???
func isCanonicalUnresolvedTarget(target string) bool {
	if !basetypes.IsUnresolvedTarget(target) {
		return false
	}
	return basetypes.ParseUnifiedNodeID(target).Name != ""
}

// isStubTarget ??????ID?????resolver ?????canonical stub ???????
func isStubTarget(to, source string) bool {
	if basetypes.IsStdlibSource(source) || basetypes.IsExternalSource(source) {
		return true
	}
	return isCanonicalUnresolvedTarget(to)
}

// stubTargetTrailingNameMatches ??? stub ?????????????????name??
// ??????????? ID ????????? canonical unresolved target??
func stubTargetTrailingNameMatches(to, name string) bool {
	tn := basetypes.ParseUnifiedNodeID(to)
	if tn.Name == "" {
		return false
	}
	return tn.Name == name
}

// stubEdgeTargets ??? resolver ???????????????????canonical stub ???????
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
