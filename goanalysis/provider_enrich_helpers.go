package goanalysis

import (
	"context"
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// sourceColumn converts a one-based go/token column into an optional zero-based edge column.
func sourceColumn(position token.Position) *int {
	if position.Column <= 0 {
		return nil
	}
	column := position.Column - 1
	return &column
}

// findContainingFunc finds the innermost function/method node containing the given position.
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
		if n.Kind != basetypes.KindFunction && n.Kind != basetypes.KindMethod {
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

// inferEdgeKindFromObj infers the edge kind from a go/types object type.
func inferEdgeKindFromObj(obj types.Object) basetypes.EdgeKind {
	switch obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName:
		return basetypes.EdgeReferences
	case *types.Var, *types.Const:
		return basetypes.EdgeReads
	default:
		return ""
	}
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
		return []basetypes.NodeKind{basetypes.KindVariable}
	default:
		return nil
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
