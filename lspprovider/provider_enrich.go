package lspprovider

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// Enrich 核心语义增强入口，按阶段执行：hover → implementation → call hierarchy → type hierarchy → references。
func (p *Provider) Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	if err := p.EnsureClient(absRoot); err != nil {
		return nil, err
	}

	result := &semtypes.EnrichResult{Provider: p.Name()}
	if len(p.languages) > 0 {
		result.Language = p.languages[0]
	}
	result.SymbolsTotal = p.countEnrichableSymbols(ctx, g)
	started := time.Now()

	loc := newNodeLocator(g, p.languages)
	metrics := &enrichMetrics{}
	var wg sync.WaitGroup
	var callHierarchyOK bool // D7: 追踪 callHierarchy 是否产生有效结果

	// 阶段 1: hover——为 enrichable 节点补充 semantic_type 元数据
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.enrichPhaseHover(ctx, g, absRoot, metrics)
	}()
	wg.Wait()

	// 阶段 2: 实现关系——为 interface 类型节点查询 implementations
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.enrichPhaseImpl(ctx, g, loc, absRoot, result)
	}()
	wg.Wait()

	// 阶段 3: 调用层级——为 function/method 节点建立 calls 关系
	// D7+D9: 如果 callHierarchy 不支持或返回空结果，触发 Definition 兜底
	wg.Add(1)
	go func() {
		defer wg.Done()
		callHierarchyOK = p.enrichPhaseCallHierarchy(ctx, g, loc, absRoot, result)
	}()
	wg.Wait()
	// D7: callHierarchy 未产生有效结果时，通过 definition 补充 calls 边
	if !callHierarchyOK {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.enrichPhaseCallDefFallback(ctx, g, loc, absRoot, result)
		}()
		wg.Wait()
	}

	// 阶段 4: 类型层级——为 type 节点建立 extends/implements 关系
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.enrichPhaseTypeHierarchy(ctx, g, loc, absRoot, result)
	}()
	wg.Wait()

	// 阶段 4.5: 定义降级——针对不支持 Hierarchy 的 LSP，通过 Definition 提取 calls/extends
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.enrichPhaseDefinitionFallback(ctx, g, loc, absRoot, result)
	}()
	wg.Wait()

	// 阶段 5: 引用确认——对低置信边做 reference 确认
	targets := p.collectEnrichTargets(ctx, g)
	wg.Add(1)
	go func() {
		defer wg.Done()
		p.enrichPhaseReferences(ctx, g, loc, absRoot, targets, result)
	}()
	wg.Wait()

	// Aggregate metrics from all phases
	result.NodesEnriched = metrics.enriched
	result.SymbolsCovered = metrics.enriched
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}
	result.DurationMs = time.Since(started).Milliseconds()

	if p.logger != nil {
		p.logger.Sugar().Infow("lspprovider enrich finished",
			"provider", p.Name(),
			"duration_ms", result.DurationMs,
			"edges_added", result.EdgesAdded,
			"edges_confirmed", result.EdgesConfirmed,
			"nodes_enriched", result.NodesEnriched,
			"symbols_covered", result.SymbolsCovered,
			"symbols_total", result.SymbolsTotal,
		)
	}
	return result, nil
}

// EnrichFile 执行 LSP Provider 的单文件初始化增强。
func (p *Provider) EnrichFile(ctx context.Context, _ memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	handle, err := p.AcquireDoc(absRoot, filePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = p.ReleaseDoc(handle) }()
	lang := ""
	if len(p.languages) > 0 {
		lang = p.languages[0]
	}
	return &semtypes.EnrichResult{
		Provider:   p.Name(),
		Language:   lang,
		DurationMs: time.Since(started).Milliseconds(),
	}, nil
}

// countEnrichableSymbols 统计可参与语义增强的符号总数。
func (p *Provider) countEnrichableSymbols(ctx context.Context, g memstore.ContextStore) int {
	count := 0
	for _, n := range memstore.MustReadAllNodes(context.Background(), g) {
		if !isEnrichableNode(n) || !p.languageMatches(n.Language) {
			continue
		}
		count++
	}
	return count
}

// collectEnrichTargets 收集需要做 references 确认的低置信边目标。
func (p *Provider) collectEnrichTargets(ctx context.Context, g memstore.ContextStore) []enrichTarget {
	targets := make([]enrichTarget, 0)
	for _, e := range memstore.MustReadAllEdges(context.Background(), g) {
		if e == nil || e.Confidence >= 1.0 {
			continue
		}
		fromNode := memstore.MustReadNode(context.Background(), g, e.From)
		if fromNode == nil || !p.languageMatches(fromNode.Language) {
			continue
		}
		targets = append(targets, enrichTarget{node: fromNode, edge: e})
	}
	return targets
}
