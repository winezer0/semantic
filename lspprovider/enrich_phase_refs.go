package lspprovider

import (
	"context"
	"sync"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/graphread"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// enrichPhaseReferences 执行引用确认阶段：对低置信边做 references 查询，确认已有边或补充新的 references 边。
func (p *Provider) enrichPhaseReferences(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, targets []enrichTarget, result *semtypes.EnrichResult) {
	type referenceResult struct {
		target enrichTarget
		node   *basetypes.Node
		refs   []lspclient.Location
	}

	results := make(chan referenceResult, len(targets))
	sem := make(chan struct{}, p.maxParallel)
	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func(target enrichTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			toNode := graphread.Node(ctx, g, target.edge.To)
			if toNode == nil {
				return
			}
			handle, err := p.AcquireDoc(absRoot, toNode.FilePath)
			if err != nil {
				return
			}
			src := p.GetSource(absRoot, toNode.FilePath)
			col := identifierColumn(src, toNode.StartLine, toNode.Name, toNode.StartCol)
			refs, err := p.FindReferences(absRoot, toNode.FilePath, toNode.StartLine-1, col, false)
			_ = p.ReleaseDoc(handle)
			if err != nil || len(refs) == 0 {
				return
			}
			results <- referenceResult{target: target, node: toNode, refs: refs}
		}(target)
	}
	wg.Wait()
	close(results)

	for item := range results {
		p.applyReferenceLocations(ctx, g, loc, absRoot, item.target.node, item.target.edge, item.node, item.refs, result)
	}
}

// findEdgeSourceNode 通过 locator 从边信息中定位源节点。
func findEdgeSourceNode(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, e *basetypes.Edge) *basetypes.Node {
	if loc == nil || e == nil {
		return nil
	}
	n := loc.matchPathRangeName(e.SourceFile, e.Line, e.Line, e.From)
	if n == nil {
		n = graphread.Node(ctx, g, e.From)
	}
	return n
}
