package goanalysis

import (
	"cmp"
	"context"
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
)

// orderedObjectIdentifiers visits compiler objects in source order instead of map order.
func orderedObjectIdentifiers(objects map[*ast.Ident]types.Object) []*ast.Ident {
	identifiers := make([]*ast.Ident, 0, len(objects))
	for ident := range objects {
		if ident != nil {
			identifiers = append(identifiers, ident)
		}
	}
	slices.SortFunc(identifiers, func(a, b *ast.Ident) int { return cmp.Compare(a.Pos(), b.Pos()) })
	return identifiers
}

// findReferenceOccurrence matches only the proven use site, never a sibling reference.
func findReferenceOccurrence(ctx context.Context, g memstore.ContextStore, req referenceStubClaim) (*basetypes.Edge, error) {
	if req.sourceFile == "" || req.line <= 0 || req.position.Column <= 0 {
		return nil, nil
	}
	for _, kind := range claimableEdgeKindsForObject(req.object) {
		edge, err := enrich.FindMatchingEdgeAt(ctx, g, enrich.EdgeLocationMatch{
			From: req.callerID, To: req.targetID, Kind: kind, SourceFile: req.sourceFile,
			Line: req.line, SourceCol: sourceColumn(req.position),
		})
		if err != nil || edge != nil {
			return edge, err
		}
	}
	return nil, nil
}

type definitionOccurrence struct {
	file     string
	position token.Position
	object   types.Object
}

// matchDefinitionOccurrence rejects ambiguous declarations instead of choosing graph iteration order.
func matchDefinitionOccurrence(ctx context.Context, g memstore.ContextStore, req definitionOccurrence) (*basetypes.Node, error) {
	nodes, err := g.GetFileNodesContext(ctx, req.file)
	if err != nil {
		return nil, err
	}
	var candidates []*basetypes.Node
	for _, node := range nodes {
		if node.Name == req.object.Name() && node.StartLine == req.position.Line && enrich.IsExpectedKind(node.Kind, inferExpectedKindsFromObj(req.object)) {
			candidates = append(candidates, node)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	var exact *basetypes.Node
	for _, node := range candidates {
		if node.StartCol != req.position.Column {
			continue
		}
		if exact != nil {
			return nil, nil
		}
		exact = node
	}
	return exact, nil
}
