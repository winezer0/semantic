package lspprovider

import (
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// enrichPhaseReferences 执行引用确认阶段：对低置信边做 references 查询，确认已有边或补充新的 references 边。
func (p *Provider) enrichPhaseReferences(g memstore.Store, loc *nodeLocator, absRoot string, targets []enrichTarget, result *semtypes.EnrichResult) {
	for _, t := range targets {
		toNode := g.GetNode(t.edge.To)
		if toNode == nil {
			continue
		}
		handle, err := p.AcquireDoc(absRoot, toNode.FilePath)
		if err != nil {
			continue
		}
		src := p.GetSource(absRoot, toNode.FilePath)
		col := identifierColumn(src, toNode.StartLine, toNode.Name, toNode.StartCol)
		refs, err := p.FindReferences(absRoot, toNode.FilePath, toNode.StartLine-1, col, false)
		_ = p.ReleaseDoc(handle)
		if err != nil || len(refs) == 0 {
			continue
		}
		p.applyReferenceLocations(g, loc, absRoot, t.node, t.edge, toNode, refs, result)
	}
}

// findEdgeSourceNode 通过 locator 从边信息中定位源节点。
func findEdgeSourceNode(g memstore.Store, loc *nodeLocator, e *basetypes.Edge) *basetypes.Node {
	if loc == nil || e == nil {
		return nil
	}
	n := loc.matchPathRangeName(e.SourceFile, e.Line, e.Line, e.From)
	if n == nil {
		n = g.GetNode(e.From)
	}
	return n
}
