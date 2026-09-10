package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspstrategy"
	"github.com/winezer0/semantic/semtypes"
)

// enrichPhaseCallDefFallback 通过 textDocument/definition 为 function/method 节点补充 calls 边。
// 当 callHierarchy 不支持或返回空结果时触发，作为 calls 边的兜底提取策略。
//
// 工作原理：
// 遍历所有 function/method 节点的 outgoing 低置信度 calls 边（来自 AST 阶段的 stub），
// 通过 definition 查询定位目标定义位置，将 stub 边升级为精确的 calls 边。
// 如果 AST 阶段未生成 stub 边，则跳过（无从降级查询）。
func (p *Provider) enrichPhaseCallDefFallback(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, result *semtypes.EnrichResult) error {
	if p.logger != nil {
		p.logger.DebugContext(ctx, "Call definition fallback started", "provider", p.Name())
	}
	// 收集所有需要降级查询的 calls 未决边
	var targets []enrichTarget
	edges, err := g.AllEdgesContext(ctx)
	if err != nil {
		return fmt.Errorf("read unresolved call edges: %w", err)
	}
	for _, e := range edges {
		if e == nil || e.Kind != basetypes.EdgeCalls || basetypes.OriginScore(e.Origin) >= basetypes.OriginScore(basetypes.OriginLSPResolved) {
			continue
		}
		if !basetypes.IsUnresolvedTarget(e.To) {
			continue
		}
		fromNode, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return fmt.Errorf("read call source node: %w", err)
		}
		if fromNode == nil || !p.languageMatches(fromNode.Language) {
			continue
		}
		// 只处理 function/method 节点的 calls 边
		if fromNode.Kind != basetypes.KindFunction && fromNode.Kind != basetypes.KindMethod {
			continue
		}
		targets = append(targets, enrichTarget{node: fromNode, edge: e})
	}
	if len(targets) == 0 {
		if p.logger != nil {
			p.logger.DebugContext(ctx, "call definition fallback: no unresolved calls edges found")
		}
		return nil
	}
	for _, t := range targets {
		handle, err := p.AcquireDoc(absRoot, t.edge.SourceFile)
		if err != nil {
			continue
		}
		src := p.GetSource(absRoot, t.edge.SourceFile)
		// 提取符号名称
		name := basetypes.UnresolvedName(t.edge.To)
		if len(name) > 0 && name[0] == '*' {
			name = name[1:]
		}
		searchName := ExtractSymbolName(name)
		col := identifierColumn(src, t.edge.Line, searchName, 0)
		defs, err := p.Definition(absRoot, t.edge.SourceFile, t.edge.Line-1, col)
		_ = p.ReleaseDoc(handle)
		if err != nil || len(defs) == 0 {
			continue
		}
		// Map definition locations to graph nodes and upgrade the matched occurrence.
		for _, def := range defs {
			defNode := loc.matchLocation(absRoot, def)
			if defNode == nil {
				continue
			}
			// 跳过 interface 类型（接口声明本身不可被调用）
			if defNode.Kind == basetypes.KindInterface {
				continue
			}
			// Remove only the unresolved occurrence being upgraded.
			if _, err := enrich.RemoveEdgeExact(ctx, g, t.edge); err != nil {
				return fmt.Errorf("remove fallback call edge: %w", err)
			}
			// Add or confirm the resolved edge at the same source location.
			existing, err := enrich.FindMatchingEdgeAt(ctx, g, enrich.EdgeLocationMatch{
				From: t.edge.From, To: defNode.ID, Kind: t.edge.Kind,
				SourceFile: t.edge.SourceFile, Line: t.edge.Line,
			})
			if err != nil {
				return fmt.Errorf("find fallback call edge: %w", err)
			}
			if existing != nil {
				if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
					enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
					result.EdgesConfirmed++
				}
			} else {
				// 使用策略层构建带 hint 的认领参数
				lang := t.node.Language
				if lang == "" && len(p.languages) > 0 {
					lang = p.languages[0]
				}
				st := lspstrategy.Resolve(p.Name(), lang)
				spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
					FromNode: t.node,
					ToNode:   defNode,
					Kind:     basetypes.EdgeCalls,
					Line:     t.edge.Line,
				})
				upgraded := enrich.ClaimBestStubCandidate(ctx, g, spec)
				if upgraded == nil {
					spec.Line = 0
					upgraded = enrich.ClaimBestStubCandidate(ctx, g, spec)
				}
				if upgraded != nil {
					enrich.ConfirmEdgeInStore(ctx, g, upgraded, p.Name())
					result.EdgesConfirmed++
				} else {
					enrich.AddSemanticEdge(ctx, g, t.edge.From, defNode.ID, basetypes.EdgeCalls, t.edge.SourceFile, t.edge.Line, p.Name(), basetypes.OriginLSPResolved)
					result.EdgesAdded++
				}
			}
			// Continue checking remaining definitions instead of breaking on first match
		}
	}
	if p.logger != nil {
		p.logger.DebugContext(ctx, "Call definition fallback finished",
			"provider", p.Name(),
			"targets", len(targets),
			"confirmed", result.EdgesConfirmed,
			"added", result.EdgesAdded,
		)
	}
	return nil
}
