package goanalysis

import (
	"fmt"
	"go/types"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/pathmatch"
)

// claimAndUpgradeStub attempts to claim an existing canonical unresolved edge from callerID.
// Returns the upgraded edge on success, nil otherwise.
func (e *externalsAttribution) claimAndUpgradeStub(callerID, importPath string, obj types.Object, newTarget, sourceFile string, line int) (*basetypes.Edge, error) {
	if edge, err := e.claimByExactStub(callerID, importPath, obj, newTarget); err != nil {
		return nil, fmt.Errorf("claim exact stub: %w", err)
	} else if edge != nil {
		return edge, nil
	}
	if edge, err := e.claimByLineAndName(callerID, importPath, obj, newTarget, sourceFile, line); err != nil {
		return nil, fmt.Errorf("claim line stub: %w", err)
	} else if edge != nil {
		return edge, nil
	}
	return nil, nil
}

// claimByExactStub matches the resolver's exact canonical stub target and upgrades it.
func (e *externalsAttribution) claimByExactStub(callerID string, importPath string, obj types.Object, newTarget string) (*basetypes.Edge, error) {
	candidates := stubEdgeTargets(e.repoPrefix, importPath, obj)
	for _, target := range candidates {
		edge, err := enrich.FindMatchingEdgeByKinds(e.ctx, e.g, callerID, target, edgeKindsForObject(obj))
		if err != nil {
			return nil, fmt.Errorf("find stub edge: %w", err)
		}
		if edge == nil {
			continue
		}
		oldKey := basetypes.EdgeKeyOf(edge)
		edge.To = newTarget
		if err := e.g.ReindexEdgeByKeyContext(e.ctx, oldKey, edge); err != nil {
			return nil, fmt.Errorf("reindex claimed edge: %w", err)
		}
		enrich.ConfirmEdgeInStore(e.ctx, e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge, nil
	}
	return nil, nil
}

// claimByLineAndName matches canonical unresolved edges by import path, line, and symbol.
func (e *externalsAttribution) claimByLineAndName(callerID, importPath string, obj types.Object, newTarget, sourceFile string, line int) (*basetypes.Edge, error) {
	if line <= 0 {
		return nil, nil
	}
	name := obj.Name()
	if name == "" {
		return nil, nil
	}
	expected := wantedEdgeKind(obj)
	edges, err := e.g.GetOutEdgesContext(e.ctx, callerID)
	if err != nil {
		return nil, fmt.Errorf("read caller edges: %w", err)
	}
	for _, edge := range edges {
		if edge.Line != line {
			continue
		}
		if sourceFile != "" && edge.SourceFile != "" && !sameSourceFile(edge.SourceFile, sourceFile) {
			continue
		}
		if expected != "" && !containsEdgeKind(edgeKindsForObject(obj), edge.Kind) {
			continue
		}
		if !isStubTarget(edge) {
			continue
		}
		targetInfo := pathmatch.NodeInfoFromID(edge.To, edge.TargetModuleClass)
		if importPath != "" && targetInfo.Module != "" && targetInfo.Module != importPath {
			continue
		}
		if importPath != "" && targetInfo.Module == "" && targetInfo.Kind != basetypes.KindMethod {
			continue
		}
		if targetInfo.Owner != "" && targetInfo.Owner != externalReceiverType(obj) {
			continue
		}
		if receiverType, _ := edge.Meta[basetypes.MetaReceiverType].(string); receiverType != "" && receiverType != externalReceiverType(obj) {
			continue
		}
		if !stubTargetTrailingNameMatches(edge.To, name) {
			continue
		}
		oldKey := basetypes.EdgeKeyOf(edge)
		edge.To = newTarget
		if err := e.g.ReindexEdgeByKeyContext(e.ctx, oldKey, edge); err != nil {
			return nil, fmt.Errorf("reindex claimed edge: %w", err)
		}
		enrich.ConfirmEdgeInStore(e.ctx, e.g, edge, e.provider)
		e.edgesUpgraded++
		return edge, nil
	}
	return nil, nil
}

// edgeKindsForObject returns parser edge kinds that may represent one go/types use.
func edgeKindsForObject(obj types.Object) []basetypes.EdgeKind {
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

func containsEdgeKind(kinds []basetypes.EdgeKind, want basetypes.EdgeKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}

func sameSourceFile(left, right string) bool {
	left = filepath.ToSlash(filepath.Clean(left))
	right = filepath.ToSlash(filepath.Clean(right))
	return left == right || strings.TrimPrefix(left, "./") == strings.TrimPrefix(right, "./")
}

func externalReceiverType(obj types.Object) string {
	fn, ok := obj.(*types.Func)
	if !ok || fn.Signature() == nil || fn.Signature().Recv() == nil {
		return ""
	}
	return receiverTypeName(fn.Signature().Recv().Type())
}

// wantedEdgeKind returns the expected EdgeKind for obj as determined by goanalysis.
func wantedEdgeKind(obj types.Object) basetypes.EdgeKind {
	if obj == nil {
		return ""
	}
	switch obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName:
		return basetypes.EdgeReferences
	case *types.Var, *types.Const:
		return basetypes.EdgeReads
	}
	return ""
}

// isCanonicalUnresolvedTarget checks if a target is an unresolved target in canonical ToNode format.
func isCanonicalUnresolvedTarget(target string) bool {
	if !basetypes.IsUnresolvedTarget(target) {
		return false
	}
	return pathmatch.NodeInfoFromID(target, basetypes.ModuleUnknown).Name != ""
}

// isStubTarget checks whether an edge targets an unresolved or external symbol.
func isStubTarget(edge *basetypes.Edge) bool {
	return edge != nil && (isCanonicalUnresolvedTarget(edge.To) || basetypes.IsExternalEdge(edge))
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

// stubEdgeTargets generates the canonical stub target IDs that the resolver would produce.
func stubEdgeTargets(repoPrefix, importPath string, obj types.Object) []string {
	if obj == nil {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	// This intentionally preserves the parser's pre-materialization lookup key.
	// It is used only to claim and retarget an existing edge; it must never be
	// persisted as the canonical external node identity.
	return []string{
		basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: name, PkgName: importPath, IsResolved: true}.ToNodeID(),
	}
}
