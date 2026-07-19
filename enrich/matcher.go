package enrich

import (
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// MatchNodeByFileLine 根据文件路径+行号匹配Gortex代码节点
// SCIP、LSP语义解析结果的核心匹配逻辑
// 优先规则：找到包含该行、代码区间范围最小的内层节点（最精确符号）
func MatchNodeByFileLine(g memstore.Store, filePath string, line int) *basetypes.Node {
	return MatchNodeByFileLineAndKinds(g, filePath, line, nil)
}

// MatchNodeByFileLineAndKinds 根据文件路径、行号和期望的节点类型匹配Gortex代码节点
func MatchNodeByFileLineAndKinds(g memstore.Store, filePath string, line int, expectedKinds []basetypes.NodeKind) *basetypes.Node {
	nodes := g.GetFileNodes(filePath)

	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		if !IsExpectedKind(n.Kind, expectedKinds) {
			continue
		}
		if n.StartLine <= line && line <= n.EndLine {
			size := n.EndLine - n.StartLine
			if size < bestSize {
				best = n
				bestSize = size
			}
		}
	}
	if best != nil {
		return best
	}

	bestDist := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		if !IsExpectedKind(n.Kind, expectedKinds) {
			continue
		}
		// Compute minimum distance to either StartLine or EndLine for accurate fallback matching
		dist := abs(n.StartLine - line)
		if d2 := abs(n.EndLine - line); d2 < dist {
			dist = d2
		}
		if dist < bestDist {
			best = n
			bestDist = dist
		}
	}
	if bestDist <= 2 {
		return best
	}
	return nil
}

// IsExpectedKind 检查节点类型是否在期望的类型列表中
// 如果期望列表为空，则默认返回 true
func IsExpectedKind(k basetypes.NodeKind, expectedKinds []basetypes.NodeKind) bool {
	if len(expectedKinds) == 0 {
		return true
	}
	for _, ek := range expectedKinds {
		if k == ek {
			return true
		}
	}
	return false
}

// MatchNodeByQualName 通过完整限定名（包.类.函数）精准匹配Gortex节点
func MatchNodeByQualName(g memstore.Store, qualName string) *basetypes.Node {
	return g.GetNodeByQualName(qualName)
}

// MatchNodeByNameInFile 在指定文件内，根据符号短名称匹配节点
func MatchNodeByNameInFile(g memstore.Store, name, filePath string) *basetypes.Node {
	nodes := g.GetFileNodes(filePath)
	for _, n := range nodes {
		if n.Name == name {
			return n
		}
	}
	return nil
}

// NormalizeFilePath 将绝对路径转换为相对于代码仓库根目录的相对路径
// 统一存储格式，消除多机器路径差异
func NormalizeFilePath(absPath, repoRoot string) string {
	rel, err := filepath.Rel(repoRoot, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}

// ParseGortexID 解析Gortex节点唯一ID，拆分出文件路径与符号名称
// ID格式规范："path/to/file.go::SymbolName"，双冒号作为分隔符
func ParseGortexID(id string) (filePath, symbolName string) {
	idx := strings.LastIndex(id, "::")
	if idx < 0 {
		// 无分隔符：整个ID视为文件路径，无符号名
		return id, ""
	}
	// 前半段：文件路径；后半段：符号名称
	return id[:idx], id[idx+2:]
}

// abs 整型绝对值工具函数
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
