package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/lspstrategy"
	"github.com/winezer0/semantic/pathmatch"
	"github.com/winezer0/semantic/semtypes"
	"log/slog"
)

// enrichPhaseCallHierarchy 执行调用层级查询阶段：遍历 function/method 节点，升级 stub calls 并补充缺失的 calls 边。
// 返回本次阶段是否产生了有效的 calls 边确认/新增（用于判断是否需要触发 Definition 兜底）。
//
// 【已知设计选择】
//
//  1. 函数值引用被记为 calls 边（如 main → execHandler 通过 http.HandleFunc 注册）
//     根因：LSP call hierarchy 协议返回所有调用者/被调用者，不区分直接函数调用与函数值传递。
//     代码中 `http.HandleFunc("/exec", execHandler)` 将 execHandler 作为函数值注册，
//     但 gopls 仍将其记录为主函数的 incoming call → 最终生成 calls 边。
//     这是协议层面的固有限制，不做硬编码过滤（如排除 HandleFunc 类特定函数名），
//     因为这类过滤会随语言/框架变化而失效，且从安全分析角度保留此类引用仍有价值。
//
//  2. 接口派发调用可能产生冗余 calls 边（如 RunByInterface → VulnChild.Run）
//     当调用通过接口类型变量发起时（如 `runner.Run(cmd)`，runner 为 iface.VulnRunner），
//     gopls 的 outgoingCalls 会返回所有实现该接口方法的类型实例。
//     例如 InterfaceImpl 内嵌 VulnChild 且两者均有 Run 方法，gopls 会同时返回两者。
//     运行时目标仅为 InterfaceImpl.Run（Go 方法集不提升嵌入类型的同名方法），
//     但 VulnChild.Run 的边对接口实现遍历分析仍有参考价值。
//     后续可通过以下方案分级处理：
//     方案A：检测调用是否通过接口类型变量 → origin 降级为 lsp_dispatch（置信度 0.85）
//     方案B：检测目标是否有同名方法在更精准的类中 → 追加 dispatched_via 元数据标记
//     方案C：外部分析时按 origin 级别过滤边（lsp_resolved 优先于 lsp_dispatch）
//     当前默认采用 OriginLSPResolved，待方案A/B/C落定后按需调整。
func (p *Provider) enrichPhaseCallHierarchy(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, result *semtypes.EnrichResult) (bool, error) {
	// D9: 能力检查 — 不支持 callHierarchy 的 LSP 直接跳过，由 Definition 兜底处理
	if !p.Supports("textDocument/prepareCallHierarchy") {
		if p.logger != nil {
			p.logger.DebugContext(ctx, "LSP does not support callHierarchy, skipping phase",
				slog.String("provider", p.Name()))
		}
		return false, nil
	}
	edgesBefore := result.EdgesConfirmed + result.EdgesAdded
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return false, fmt.Errorf("read call hierarchy nodes: %w", err)
	}
	for _, n := range nodes {
		if n.Kind != basetypes.KindFunction && n.Kind != basetypes.KindMethod {
			continue
		}
		if !p.languageMatches(n.Language) {
			continue
		}
		handle, err := p.AcquireDoc(absRoot, n.FilePath)
		if err != nil {
			continue
		}
		src := p.GetSource(absRoot, n.FilePath)
		col := identifierColumn(src, n.StartLine, n.Name, n.StartCol)
		items, err := p.PrepareCallHierarchy(absRoot, n.FilePath, basetypes.ZeroBasedLineFromSourceLine(n.StartLine), col)
		_ = p.ReleaseDoc(handle)
		if err != nil || len(items) == 0 {
			continue
		}
		for _, item := range items {
			calls, err := p.OutgoingCalls(absRoot, item)
			if err == nil {
				for _, c := range calls {
					if err := p.recordHierarchyCall(ctx, g, absRoot, loc, n, c.To, c.FromRanges, true, result); err != nil {
						return false, err
					}
				}
			}
			incoming, err := p.IncomingCalls(absRoot, item)
			if err == nil {
				for _, ic := range incoming {
					if err := p.recordHierarchyCall(ctx, g, absRoot, loc, n, ic.From, ic.FromRanges, false, result); err != nil {
						return false, err
					}
				}
			}
		}
	}
	return (result.EdgesConfirmed + result.EdgesAdded) > edgesBefore, nil
}

// recordHierarchyCall 将单次调用层级结果写入图。
//
// 过滤规则：
//   - 跳过接口类型节点：LSP call hierarchy 可能将方法所属的接口类型声明作为目标返回，
//     但接口类型本身不可被调用（被调用的是接口上的方法），应过滤 KindInterface 目标
//     以避免产生形如 RunByInterface --calls--> VulnRunner 的无效边。
func (p *Provider) recordHierarchyCall(ctx context.Context, g memstore.ContextStore, absRoot string, loc *nodeLocator, n *basetypes.Node, other lspclient.CallHierarchyItem, callRanges []lspclient.Range, asOutgoing bool, result *semtypes.EnrichResult) error {
	if loc == nil || n == nil || result == nil {
		return nil
	}
	otherNode := loc.matchCallHierarchyItem(absRoot, other)
	if otherNode == nil {
		return nil
	}
	if otherNode.Kind == basetypes.KindInterface {
		return nil
	}
	if n.Kind == basetypes.KindInterface {
		return nil
	}
	from, to := n, otherNode
	if !asOutgoing {
		from, to = otherNode, n
	}
	if from.ID == to.ID {
		return nil
	}
	outEdges, err := g.GetOutEdgesContext(ctx, from.ID)
	if err != nil {
		return fmt.Errorf("read call edges: %w", err)
	}
	if p.logger != nil {
		p.logger.DebugContext(ctx, "recordHierarchyCall",
			slog.String("from", from.Name),
			slog.String("to", to.Name),
			slog.Bool("asOutgoing", asOutgoing),
			slog.Int("fromOutEdges", len(outEdges)),
		)
	}
	// Resolve strategy hints before matching the concrete call occurrence.
	lang := n.Language
	if lang == "" && len(p.languages) > 0 {
		lang = p.languages[0]
	}
	st := lspstrategy.Resolve(p.Name(), lang)
	var coordinates *basetypes.SourceCoordinateMap
	if len(callRanges) > 0 {
		source, err := p.sourceForLSPResponse(absoluteResponsePath(absRoot, from.FilePath))
		if err != nil {
			return fmt.Errorf(readLSPCallRangeSourceError, from.FilePath, err)
		}
		coordinates = basetypes.NewSourceCoordinateMap(source)
	}
	edgeLine, edgeCol, err := hierarchyCallLocation(callRanges, from.StartLine, coordinates, p.negotiatedPositionEncoding())
	if err != nil {
		return fmt.Errorf(mapLSPCallRangeError, err)
	}
	existing, err := enrich.FindMatchingEdgeAt(ctx, g, enrich.EdgeLocationMatch{
		From: from.ID, To: to.ID, Kind: basetypes.EdgeCalls,
		SourceFile: from.FilePath, Line: edgeLine, SourceCol: edgeCol,
	})
	if err != nil {
		return fmt.Errorf("find call edge: %w", err)
	}
	if existing != nil {
		if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
			if err := enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, existing, p.Name(), basetypes.OriginLSPResolved); err != nil {
				return fmt.Errorf("confirm call edge: %w", err)
			}
			result.EdgesConfirmed++
		}
		return nil
	}
	// 缺陷修复: 精确 ID 匹配失败后,尝试按 name 语义匹配 UNRS stub
	// 解决 AST 的 UNRS target ID 与 LSP 的 NODE target ID 格式不一致导致的匹配失败
	// UNRS stub 的 FilePath 为空,无法通过 file+name 匹配,需要特殊处理
	toInfo := pathmatch.NodeInfoFromNode(to)
	for _, e := range outEdges {
		if e.Kind != basetypes.EdgeCalls || e.Origin == "" {
			continue
		}
		eTo, err := enrich.ReadEdgeTargetInfo(ctx, g, e)
		if err != nil {
			return fmt.Errorf("read call edge target: %w", err)
		}
		// 匹配逻辑: 名称 + (文件匹配 或 UNRS stub 无文件信息)
		if pathmatch.SameSymbolLocation(eTo, toInfo, true) {
			// 找到 UNRS stub → 升级:修改目标为 LSP 解析的精确节点
			if _, err := enrich.ReplaceAndConfirmEdge(ctx, g, e, to.ID, p.Name(), basetypes.OriginLSPResolved); err != nil {
				return fmt.Errorf("replace call edge: %w", err)
			}
			result.EdgesConfirmed++
			result.SemanticUpgrades++
			return nil
		}
	}
	// 使用策略层构建带 hint 的认领参数（先按行号+名称，再按精确名称）
	spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
		FromNode: from,
		ToNode:   to,
		Kind:     basetypes.EdgeCalls,
		Line:     edgeLine,
	})
	upgraded, err := enrich.ClaimBestStubCandidate(ctx, g, spec, p.Name(), "")
	if err != nil {
		return fmt.Errorf("claim call candidate: %w", err)
	}
	if upgraded == nil {
		spec.Line = 0
		upgraded, err = enrich.ClaimBestStubCandidate(ctx, g, spec, p.Name(), "")
		if err != nil {
			return fmt.Errorf("claim call candidate without line: %w", err)
		}
	}
	if upgraded != nil {
		result.EdgesConfirmed++
		return nil
	}
	if _, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
		From: from.ID, To: to.ID, Kind: basetypes.EdgeCalls,
		SourceFile: from.FilePath, Line: edgeLine, SourceCol: edgeCol,
		Provider: p.Name(), Origin: basetypes.OriginLSPResolved,
	}); err != nil {
		return fmt.Errorf("persist call edge: %w", err)
	}
	result.EdgesAdded++
	return nil
}
