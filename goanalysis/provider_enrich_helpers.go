package goanalysis

import (
	"go/token"
	"go/types"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// findContainingFunc 查找包含指定位置的最内层函数/方法节点。
func findContainingFunc(g memstore.Store, absRoot string, pos token.Position) *basetypes.Node {
	relPath := relativePath(pos.Filename, absRoot)
	if relPath == "" {
		return nil
	}

	nodes := g.GetFileNodes(relPath)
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
	return best
}

// inferEdgeKindFromObj 根据 go/types 对象类型推断边类型。
func inferEdgeKindFromObj(obj types.Object) basetypes.EdgeKind {
	switch obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName:
		return basetypes.EdgeReferences
	case *types.Var:
		return basetypes.EdgeReferences
	case *types.Const:
		return basetypes.EdgeReferences
	default:
		return ""
	}
}

// inferExpectedKindsFromObj 根据 go/types 对象类型推断期望的 Gortex 节点类型。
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

// objectID 为 go/types 对象生成稳定字符串 ID。
func objectID(obj types.Object) string {
	if obj.Pkg() != nil {
		return obj.Pkg().Path() + "." + obj.Name()
	}
	return obj.Name()
}

// relativePath 将绝对路径转换为仓库相对路径。
// 若文件不在仓库内（标准库、依赖），返回空字符串。
func relativePath(absPath, repoRoot string) string {
	if !strings.HasPrefix(absPath, repoRoot) {
		return ""
	}
	rel, err := filepath.Rel(repoRoot, absPath)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}
