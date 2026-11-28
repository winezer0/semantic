package goanalysis

import (
	"context"
	"fmt"
	"go/token"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

type referenceStubClaim struct {
	callerID     string
	object       types.Object
	targetID     string
	receiverType string
	sourceFile   string
	line         int
	provider     string
	absRoot      string
	position     token.Position
	external     bool
}

// redundantInterfaceDispatch suppresses a concrete call when an interface call owns the site.
func redundantInterfaceDispatch(ctx context.Context, g memstore.ContextStore, callerID, targetID string, line int) (bool, error) {
	target, err := g.GetNodeContext(ctx, targetID)
	if err != nil {
		return false, fmt.Errorf("read target node %q: %w", targetID, err)
	}
	if target == nil || target.Kind != basetypes.KindMethod || target.Name == "" {
		return false, nil
	}
	edges, err := g.GetOutEdgesContext(ctx, callerID)
	if err != nil {
		return false, fmt.Errorf("read caller edges %q: %w", callerID, err)
	}
	for _, edge := range edges {
		if edge == nil || edge.Kind != basetypes.EdgeCalls || edge.To == targetID || edge.Line != line {
			continue
		}
		candidate, err := g.GetNodeContext(ctx, edge.To)
		if err != nil {
			return false, fmt.Errorf("read candidate node %q: %w", edge.To, err)
		}
		if candidate == nil || candidate.Kind != basetypes.KindMethod || candidate.Name != target.Name || candidate.TypeName == "" {
			continue
		}
		isInterface, err := hasInterfaceType(ctx, g, candidate.TypeName, candidate.RepoPrefix)
		if err != nil {
			return false, err
		}
		if isInterface {
			return true, nil
		}
	}
	return false, nil
}

// methodReceiverIsInterface reports compiler-proven interface method declarations.
func methodReceiverIsInterface(object types.Object) bool {
	function, ok := object.(*types.Func)
	if !ok || function.Signature() == nil || function.Signature().Recv() == nil {
		return false
	}
	receiver := function.Signature().Recv().Type()
	if pointer, ok := receiver.(*types.Pointer); ok {
		receiver = pointer.Elem()
	}
	return types.IsInterface(receiver)
}

// hasInterfaceType reports whether a repository contains a matching interface.
func hasInterfaceType(ctx context.Context, g memstore.ContextStore, name, repoPrefix string) (bool, error) {
	nodes, err := findNodesByNameInRepo(ctx, g, name, repoPrefix)
	if err != nil {
		return false, fmt.Errorf("find interface candidates %q: %w", name, err)
	}
	for _, node := range nodes {
		if node != nil && node.Kind == basetypes.KindInterface {
			return true, nil
		}
	}
	return false, nil
}

// claimReferenceStub claims one parser edge using compiler object identity.
func claimReferenceStub(ctx context.Context, g memstore.ContextStore, externals *externalsAttribution, req referenceStubClaim) (bool, error) {
	if req.external {
		upgraded, err := externals.claimAndUpgradeStub(externalStubClaim{
			callerID: req.callerID, importPath: objectImportPath(req.object), object: req.object,
			newTarget: req.targetID, receiverType: req.receiverType, sourceFile: req.sourceFile,
			line: req.line, column: sourceColumn(req.position),
		})
		if err != nil || upgraded != nil {
			return upgraded != nil, err
		}
	}
	claimReq := objectClaimRequest{
		callerID: req.callerID, object: req.object, targetID: req.targetID,
		sourceFile: req.sourceFile, line: req.line, provider: req.provider,
		column: sourceColumn(req.position),
	}
	upgraded, err := claimDeclarationTypeStub(ctx, g, req.absRoot, req.position, claimReq)
	if err != nil || upgraded != nil {
		return upgraded != nil, err
	}
	upgraded, err = claimResolvedObjectStub(ctx, g, claimReq)
	if err == nil && upgraded != nil {
		err = normalizeLocalReference(ctx, g, upgraded, req.object)
	}
	return upgraded != nil, err
}
