package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"path/filepath"
)

// nodeLocator 维护图节点到文件的索引，用于将 LSP 返回的位置信息匹配到图节点。
type nodeLocator struct {
	byFile     map[string][]*basetypes.Node
	byFileName map[string]map[string][]*basetypes.Node
}

// newNodeLocator 基于图创建节点定位器。
// 仅索引已解析的真实节点（NODE:: 前缀），过滤 UNRS 占位符节点，
// 避免后续匹配阶段将 UNRS 占位符当作有效的 from/to 目标返回。
func newNodeLocator(ctx context.Context, g memstore.ContextStore, languages []string) (*nodeLocator, error) {
	idx := &nodeLocator{byFile: make(map[string][]*basetypes.Node), byFileName: make(map[string]map[string][]*basetypes.Node)}
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read graph nodes: %w", err)
	}
	for _, n := range nodes {
		if n == nil || n.Kind == basetypes.KindFile {
			continue
		}
		// 过滤 UNRS 占位符节点：定位器只索引已解析的真实节点，
		// 避免后续 matchPathRangeName / matchCallHierarchyItem 返回 UNRS 导致泄漏
		if basetypes.IsUnresolvedTarget(n.ID) {
			continue
		}
		if len(languages) > 0 && !nodeLocatorLanguageMatch(n.Language, languages) {
			continue
		}
		idx.byFile[n.FilePath] = append(idx.byFile[n.FilePath], n)
		if n.Name == "" {
			continue
		}
		nameIdx := idx.byFileName[n.FilePath]
		if nameIdx == nil {
			nameIdx = make(map[string][]*basetypes.Node)
			idx.byFileName[n.FilePath] = nameIdx
		}
		nameIdx[n.Name] = append(nameIdx[n.Name], n)
	}
	return idx, nil
}

// matchLocation 将 LSP Location 匹配到图节点。
func (idx *nodeLocator) matchLocation(absRoot string, loc lspclient.Location) *basetypes.Node {
	return idx.matchPathRangeName(uriToPath(loc.URI, absRoot), basetypes.SourceLineFromZeroBased(loc.Range.Start.Line), basetypes.SourceLineFromZeroBased(loc.Range.End.Line), "")
}

// matchCallHierarchyItem 将调用层级条目匹配到图节点。
func (idx *nodeLocator) matchCallHierarchyItem(absRoot string, item lspclient.CallHierarchyItem) *basetypes.Node {
	return idx.matchPathRangeName(uriToPath(item.URI, absRoot), basetypes.SourceLineFromZeroBased(item.SelectionRange.Start.Line), basetypes.SourceLineFromZeroBased(item.SelectionRange.End.Line), item.Name)
}

// matchTypeHierarchyItem 将类型层级条目匹配到图节点。
func (idx *nodeLocator) matchTypeHierarchyItem(absRoot string, item lspclient.TypeHierarchyItem) *basetypes.Node {
	return idx.matchPathRangeName(uriToPath(item.URI, absRoot), basetypes.SourceLineFromZeroBased(item.SelectionRange.Start.Line), basetypes.SourceLineFromZeroBased(item.SelectionRange.End.Line), item.Name)
}

// matchReferenceContainer 匹配引用所在的容器节点。
func (idx *nodeLocator) matchReferenceContainer(filePath string, line int) *basetypes.Node {
	nodes := idx.byFile[filepath.ToSlash(filePath)]
	var best *basetypes.Node
	bestSize, bestDist := int(^uint(0)>>1), int(^uint(0)>>1)
	for _, n := range nodes {
		if n == nil || !isReferenceContainerKind(n.Kind) {
			continue
		}
		if nodeContainsLine(n, line) {
			size := nodeSpan(n)
			if best == nil || size < bestSize || (size == bestSize && absInt(n.StartLine-line) < bestDist) {
				best, bestSize, bestDist = n, size, absInt(n.StartLine-line)
			}
		}
	}
	if best != nil {
		return best
	}
	return idx.matchPathRangeName(filePath, line, line, "")
}

// matchPathRangeName 在指定文件的指定行范围内匹配节点。
func (idx *nodeLocator) matchPathRangeName(filePath string, startLine, endLine int, name string) *basetypes.Node {
	filePath = filepath.ToSlash(filePath)
	if filePath == "" {
		return nil
	}
	if endLine < startLine {
		endLine = startLine
	}
	if name != "" {
		if byName := idx.byFileName[filePath]; byName != nil {
			if n := bestMatchingNode(byName[name], startLine, endLine); n != nil {
				return n
			}
		}
	}
	return bestMatchingNode(idx.byFile[filePath], startLine, endLine)
}

// nodeLocatorLanguageMatch 检查语言是否在支持列表中。
func nodeLocatorLanguageMatch(lang string, languages []string) bool {
	for _, cand := range languages {
		if cand == lang {
			return true
		}
	}
	return false
}

// bestMatchingNode 在候选节点中按层级和距离选择最佳匹配。
func bestMatchingNode(nodes []*basetypes.Node, startLine, endLine int) *basetypes.Node {
	var best *basetypes.Node
	bestTier, bestSize, bestDist := 99, int(^uint(0)>>1), int(^uint(0)>>1)
	for _, n := range nodes {
		if n == nil {
			continue
		}
		tier, dist := 3, absInt(n.StartLine-startLine)
		switch {
		case n.StartLine == startLine:
			tier = 0
		case rangesOverlap(n.StartLine, effectiveEndLine(n), startLine, endLine):
			tier = 1
		case dist <= 2:
			tier = 2
		default:
			continue
		}
		size := nodeSpan(n)
		if best == nil || tier < bestTier || (tier == bestTier && size < bestSize) || (tier == bestTier && size == bestSize && dist < bestDist) {
			best, bestTier, bestSize, bestDist = n, tier, size, dist
		}
	}
	return best
}

// nodeContainsLine 检查节点范围是否包含指定行。
func nodeContainsLine(n *basetypes.Node, line int) bool {
	return n != nil && n.StartLine <= line && line <= effectiveEndLine(n)
}

// effectiveEndLine 返回节点的实际结束行号。
func effectiveEndLine(n *basetypes.Node) int {
	if n == nil {
		return 0
	}
	if n.EndLine > 0 {
		return n.EndLine
	}
	return n.StartLine
}

// nodeSpan 返回节点的行跨度。
func nodeSpan(n *basetypes.Node) int {
	if n == nil {
		return 0
	}
	end := effectiveEndLine(n)
	if end < n.StartLine {
		return 0
	}
	return end - n.StartLine
}

// rangesOverlap 判断两个行范围是否重叠。
func rangesOverlap(aStart, aEnd, bStart, bEnd int) bool {
	if aEnd < aStart {
		aEnd = aStart
	}
	if bEnd < bStart {
		bEnd = bStart
	}
	return aStart <= bEnd && bStart <= aEnd
}

// isReferenceContainerKind 判断节点类型是否可以作为引用容器。
func isReferenceContainerKind(kind basetypes.NodeKind) bool {
	switch kind {
	case basetypes.KindFunction, basetypes.KindMethod, basetypes.KindType, basetypes.KindInterface:
		return true
	default:
		return false
	}
}

// absInt 返回整数的绝对值。
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
