package goanalysis

import (
	"context"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
)

const persistLexicalReferenceErrorFormat = "persist lexical reference classification: %w"

// isFunctionCalleeUse reports whether ident is the callee position of a call.
// Function-valued references such as route registration callbacks are not call
// edges; the parser records those references separately for data-flow analysis.
// Keeping this check at the language provider boundary prevents a resolver
// upgrade from changing a reference into an execution edge.
func isFunctionCalleeUse(files []*ast.File, ident *ast.Ident) bool {
	return functionCalleePosition(files, ident) != token.NoPos
}

// functionCalleePosition returns the complete callee expression start for occurrence matching.
func functionCalleePosition(files []*ast.File, ident *ast.Ident) token.Pos {
	if ident == nil {
		return token.NoPos
	}
	for _, file := range files {
		found := token.NoPos
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			if calleeContainsIdent(call.Fun, ident) {
				found = call.Fun.Pos()
				return false
			}
			return true
		})
		if found != token.NoPos {
			return found
		}
	}
	return token.NoPos
}

func calleeContainsIdent(expr ast.Expr, ident *ast.Ident) bool {
	switch node := expr.(type) {
	case *ast.Ident:
		return node == ident
	case *ast.SelectorExpr:
		return node.Sel == ident
	case *ast.IndexExpr:
		return calleeContainsIdent(node.X, ident)
	case *ast.IndexListExpr:
		return calleeContainsIdent(node.X, ident)
	case *ast.ParenExpr:
		return calleeContainsIdent(node.X, ident)
	default:
		return false
	}
}

// sourceColumn converts a one-based go/token column into an optional one-based project column.
func sourceColumn(position token.Position) *int {
	if position.Column <= 0 {
		return nil
	}
	column := position.Column
	return &column
}

// findContainingFunc finds the innermost callable node containing the given position.
func findContainingFunc(ctx context.Context, g memstore.ContextStore, absRoot string, pos token.Position) (*basetypes.Node, error) {
	relPath := relativePath(pos.Filename, absRoot)
	if relPath == "" {
		return nil, nil
	}

	nodes, err := g.GetFileNodesContext(ctx, filepath.ToSlash(filepath.Clean(relPath)))
	if err != nil {
		return nil, fmt.Errorf("read file nodes: %w", err)
	}
	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind != basetypes.KindFunction && n.Kind != basetypes.KindMethod && n.Kind != basetypes.KindClosure {
			continue
		}
		if n.StartLine <= pos.Line && pos.Line <= n.EndLine {
			size := n.EndLine - n.StartLine
			if size < bestSize {
				best = n
				bestSize = size
			}
		}
	}
	return best, nil
}

// primaryEdgeKindForObject returns the relation used when adding a semantic edge.
func primaryEdgeKindForObject(obj types.Object) basetypes.EdgeKind {
	switch object := obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName:
		return basetypes.EdgeReferences
	case *types.Var:
		if !object.IsField() && isLocalObject(object) {
			return basetypes.EdgeReferences
		}
		return basetypes.EdgeReads
	case *types.Const:
		if isLocalObject(object) {
			return basetypes.EdgeReferences
		}
		return basetypes.EdgeReads
	default:
		return ""
	}
}

// isLocalObject identifies lexical bindings without treating fields as local storage.
func isLocalObject(object types.Object) bool {
	return object.Pkg() != nil && object.Parent() != nil && object.Parent() != object.Pkg().Scope()
}

// normalizeLocalReference preserves a compiler-proven lexical use without a memory-flow claim.
func normalizeLocalReference(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, object types.Object) error {
	if edge == nil || edge.Kind != basetypes.EdgeReads || !isLocalObject(object) || primaryEdgeKindForObject(object) != basetypes.EdgeReferences {
		return nil
	}
	replacement := *edge
	replacement.Kind = basetypes.EdgeReferences
	_, err := g.ApplyEdgeMutationContext(ctx, basetypes.EdgeMutation{
		Replacements: []basetypes.EdgeReplacement{{OldKey: basetypes.EdgeKeyOf(edge), New: &replacement}},
	})
	if err != nil {
		return fmt.Errorf(persistLexicalReferenceErrorFormat, err)
	}
	*edge = replacement
	return nil
}

// inferExpectedKindsFromObj infers the expected Gortex node kinds from a go/types object type.
func inferExpectedKindsFromObj(obj types.Object) []basetypes.NodeKind {
	switch obj.(type) {
	case *types.Func:
		return []basetypes.NodeKind{basetypes.KindFunction, basetypes.KindMethod}
	case *types.TypeName:
		return []basetypes.NodeKind{basetypes.KindType, basetypes.KindInterface}
	case *types.Var:
		return []basetypes.NodeKind{basetypes.KindParam, basetypes.KindLocal, basetypes.KindField, basetypes.KindVariable}
	case *types.Const:
		return []basetypes.NodeKind{basetypes.KindConstant, basetypes.KindVariable}
	default:
		return nil
	}
}

type objectClaimRequest struct {
	callerID   string
	object     types.Object
	targetID   string
	sourceFile string
	line       int
	provider   string
	column     *int
}

// claimResolvedObjectStub replaces a unique parser stub at the same use site.
func claimResolvedObjectStub(ctx context.Context, g memstore.ContextStore, req objectClaimRequest) (*basetypes.Edge, error) {
	if req.object == nil || req.callerID == "" || req.targetID == "" {
		return nil, nil
	}
	moduleHints := []string{}
	if req.object.Pkg() != nil {
		moduleHints = append(moduleHints, req.object.Pkg().Path())
	}
	ownerHints := []string{}
	if owner := externalReceiverType(req.object); owner != "" {
		ownerHints = append(ownerHints, owner)
	}
	for _, kind := range claimableEdgeKindsForObject(req.object) {
		claimed, err := enrich.ClaimBestStubCandidate(ctx, g, enrich.ClaimSpec{
			FromID: req.callerID, Kind: kind, NewTargetID: req.targetID, Line: req.line,
			SourceFile: req.sourceFile, Column: req.column, ExactSite: true,
			ExpectedKinds: inferExpectedKindsFromObj(req.object), OwnerHints: ownerHints,
			ModuleHints: moduleHints,
		}, req.provider, basetypes.OriginLSPResolved)
		if err != nil {
			return nil, fmt.Errorf("claim %s stub in %s: %w", kind, req.sourceFile, err)
		}
		if claimed != nil {
			return claimed, nil
		}
	}
	return nil, nil
}

// findDeclarationOwnerAtPosition finds the closest declaration node preceding a type use.
func findDeclarationOwnerAtPosition(ctx context.Context, g memstore.ContextStore, absRoot string, pos token.Position) (*basetypes.Node, error) {
	relPath := relativePath(pos.Filename, absRoot)
	if relPath == "" {
		return nil, nil
	}
	nodes, err := g.GetFileNodesContext(ctx, filepath.ToSlash(filepath.Clean(relPath)))
	if err != nil {
		return nil, fmt.Errorf("read declaration file nodes: %w", err)
	}
	wantCol := pos.Column
	var best *basetypes.Node
	for _, node := range nodes {
		if node == nil || node.StartLine != pos.Line || node.StartCol > wantCol || !isTypeDeclarationOwner(node.Kind) {
			continue
		}
		if best == nil || node.StartCol > best.StartCol {
			best = node
		}
	}
	return best, nil
}

// claimDeclarationTypeStub claims a type reference emitted from its declaration node.
func claimDeclarationTypeStub(ctx context.Context, g memstore.ContextStore, absRoot string, pos token.Position, req objectClaimRequest) (*basetypes.Edge, error) {
	if _, ok := req.object.(*types.TypeName); !ok {
		return nil, nil
	}
	owner, err := findDeclarationOwnerAtPosition(ctx, g, absRoot, pos)
	if err != nil || owner == nil || owner.ID == req.callerID {
		return nil, err
	}
	req.callerID = owner.ID
	return claimResolvedObjectStub(ctx, g, req)
}

// isTypeDeclarationOwner reports nodes that may own parser type-reference edges.
func isTypeDeclarationOwner(kind basetypes.NodeKind) bool {
	switch kind {
	case basetypes.KindParam, basetypes.KindField, basetypes.KindLocal, basetypes.KindVariable, basetypes.KindFunction, basetypes.KindMethod, basetypes.KindClosure:
		return true
	default:
		return false
	}
}

// objectID generates a stable string ID for a go/types object.
func objectID(obj types.Object) string {
	if obj.Pkg() != nil {
		return obj.Pkg().Path() + "." + obj.Name()
	}
	return obj.Name()
}

// relativePath converts an absolute path to a repo-relative path.
// Returns empty string if the file is outside the repo (stdlib, dependency).
func relativePath(absPath, repoRoot string) string {
	rel, err := filepath.Rel(repoRoot, absPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(rel))
}
