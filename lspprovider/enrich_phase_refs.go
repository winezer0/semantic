package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
	"sync"
)

// enrichPhaseReferences 执行引用确认阶段：对低置信边做 references 查询，确认已有边或补充新的 references 边。
func (p *Provider) enrichPhaseReferences(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, targets []enrichTarget, result *semtypes.EnrichResult) error {
	type referenceResult struct {
		target enrichTarget
		node   *basetypes.Node
		refs   []lspclient.Location
	}
	results := make(chan referenceResult, len(targets))
	errCh := make(chan error, len(targets))
	sem := make(chan struct{}, p.maxParallel)
	var wg sync.WaitGroup
	for _, target := range targets {
		wg.Add(1)
		go func(target enrichTarget) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			toNode, err := g.GetNodeContext(ctx, target.edge.To)
			if err != nil {
				errCh <- fmt.Errorf("read reference target node %q: %w", target.edge.To, err)
				return
			}
			if toNode == nil {
				return
			}
			handle, err := p.AcquireDoc(absRoot, toNode.FilePath)
			if err != nil {
				return
			}
			src := p.GetSource(absRoot, toNode.FilePath)
			col := identifierColumn(src, toNode.StartLine, toNode.Name, toNode.StartCol)
			refs, err := p.FindReferences(absRoot, toNode.FilePath, basetypes.ZeroBasedLineFromSourceLine(toNode.StartLine), col, false)
			_ = p.ReleaseDoc(handle)
			if err != nil || len(refs) == 0 {
				return
			}
			results <- referenceResult{target: target, node: toNode, refs: refs}
		}(target)
	}
	wg.Wait()
	close(results)
	close(errCh)
	for err := range errCh {
		return err
	}
	for item := range results {
		if err := p.applyReferenceLocations(ctx, g, loc, absRoot, item.target.node, item.target.edge, item.node, item.refs, result); err != nil {
			return fmt.Errorf("apply reference locations: %w", err)
		}
	}
	return nil
}

// findEdgeSourceNode 通过 locator 从边信息中定位源节点。
func findEdgeSourceNode(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, e *basetypes.Edge) (*basetypes.Node, error) {
	if loc == nil || e == nil {
		return nil, nil
	}
	n := loc.matchPathRangeName(e.SourceFile, e.Line, e.Line, e.From)
	if n == nil {
		var err error
		n, err = g.GetNodeContext(ctx, e.From)
		if err != nil {
			return nil, fmt.Errorf("read edge source node: %w", err)
		}
	}
	return n, nil
}
