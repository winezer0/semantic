package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/semtypes"
	"strings"
	"sync"
)

// enrichPhaseDefinitionFallback 执行定义降级阶段：
// 针对不支持 Call Hierarchy / Type Hierarchy 的 LSP（如 Pyright, Pyrefly），
// 或者虽然支持但未能成功提取的边，
// 遍历所有未决边（unresolved），通过 textDocument/definition 查询目标定义，
// 从而提取 calls 和 extends 边。
func (p *Provider) enrichPhaseDefinitionFallback(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, result *semtypes.EnrichResult) error {
	if p.logger != nil {
		p.logger.DebugContext(ctx, "Definition fallback started", "provider", p.Name())
	}
	// 收集所有需要降级查询的未决边
	var targets []enrichTarget
	edges, err := g.AllEdgesContext(ctx)
	if err != nil {
		return fmt.Errorf("read unresolved definition edges: %w", err)
	}
	for _, e := range edges {
		if e == nil || basetypes.OriginScore(e.Origin) >= basetypes.OriginScore(basetypes.OriginLSPResolved) {
			continue
		}
		if !basetypes.IsUnresolvedTarget(e.To) {
			continue
		}
		fromNode, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return fmt.Errorf("read definition source node: %w", err)
		}
		if fromNode == nil || !p.languageMatches(fromNode.Language) {
			continue
		}
		targets = append(targets, enrichTarget{node: fromNode, edge: e})
	}
	if len(targets) == 0 {
		return nil
	}
	// 并发执行 LSP 查询，图写入操作串行化
	maxParallel := p.maxParallel
	if maxParallel <= 0 {
		maxParallel = 10
	}
	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	var mu sync.Mutex
	errCh := make(chan error, len(targets))
	for _, t := range targets {
		sem <- struct{}{}
		wg.Add(1)
		go func(t enrichTarget) {
			defer func() { <-sem; wg.Done() }()
			handle, err := p.AcquireDoc(absRoot, t.edge.SourceFile)
			if err != nil {
				return
			}
			src := p.GetSource(absRoot, t.edge.SourceFile)
			// 提取符号名称
			name := basetypes.UnresolvedName(t.edge.To)
			if strings.HasPrefix(name, "*.") {
				name = name[2:]
			}
			searchName := ExtractSymbolName(name)
			col := identifierColumn(src, t.edge.Line, searchName, 0)
			defs, err := p.Definition(absRoot, t.edge.SourceFile, t.edge.Line-1, col)
			_ = p.ReleaseDoc(handle)
			if p.logger != nil {
				p.logger.DebugContext(ctx, "Definition fallback", "file", t.edge.SourceFile, "line", t.edge.Line, "name", name, "searchName", searchName, "col", col, "defs", len(defs), "err", err)
			}
			if err != nil || len(defs) == 0 {
				return
			}
			// Map definition locations to graph nodes while serializing writes.
			mu.Lock()
			defer mu.Unlock()
			for _, def := range defs {
				defNode := loc.matchLocation(absRoot, def)
				if defNode == nil {
					continue
				}
				// Replace only the unresolved occurrence being upgraded.
				if _, err := enrich.RemoveEdgeExact(ctx, g, t.edge); err != nil {
					errCh <- fmt.Errorf("remove fallback definition edge: %w", err)
					return
				}
				// Add or confirm the resolved edge at the same source location.
				existing, err := enrich.FindMatchingEdgeAt(ctx, g, enrich.EdgeLocationMatch{
					From: t.edge.From, To: defNode.ID, Kind: t.edge.Kind,
					SourceFile: t.edge.SourceFile, Line: t.edge.Line,
				})
				if err != nil {
					errCh <- fmt.Errorf("find fallback definition edge: %w", err)
					return
				}
				if existing != nil {
					if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
						enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
						result.EdgesConfirmed++
					}
				} else {
					enrich.AddSemanticEdge(ctx, g, t.edge.From, defNode.ID, t.edge.Kind, t.edge.SourceFile, t.edge.Line, p.Name(), basetypes.OriginLSPResolved)
					result.EdgesAdded++
				}
				// Continue checking remaining definitions instead of breaking on first match
			}
		}(t)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return err
	}
	return nil
}
