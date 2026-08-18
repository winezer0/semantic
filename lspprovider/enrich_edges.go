package lspprovider

import (
	"context"
	"fmt"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/lspstrategy"
	"github.com/winezer0/semantic/semtypes"
)

// enrichMetrics 存储各增强阶段的统计信息。
type enrichMetrics struct {
	hoverOK   int
	hoverErr  int
	hoverNil  int
	typeEmpty int
	enriched  int
}

// applyImplementationLocations 将实现查询结果写入图。
func (p *Provider) applyImplementationLocations(ctx context.Context, g memstore.ContextStore, absRoot string, locator *nodeLocator, iface *basetypes.Node, impls []lspclient.Location, result *semtypes.EnrichResult) error {
	if locator == nil || iface == nil || result == nil {
		return nil
	}
	lang := iface.Language
	if lang == "" && len(p.languages) > 0 {
		lang = p.languages[0]
	}
	st := lspstrategy.Resolve(p.Name(), lang)
	for _, loc := range impls {
		implNode := locator.matchLocation(absRoot, loc)
		if implNode == nil {
			continue
		}
		existing, err := enrich.FindMatchingEdge(ctx, g, implNode.ID, iface.ID, basetypes.EdgeImplements)
		if err != nil {
			return fmt.Errorf("find implementation edge: %w", err)
		}
		if existing != nil {
			if existing.Confidence < 1.0 {
				enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
				result.EdgesConfirmed++
			}
			continue
		}
		// 使用策略层构建带 hint 的认领参数（先精确名称，再按行号+名称）
		spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
			FromNode: implNode,
			ToNode:   iface,
			Kind:     basetypes.EdgeImplements,
		})
		upgraded := enrich.ClaimBestStubCandidate(ctx, g, spec)
		if upgraded == nil {
			spec.Line = implNode.StartLine
			upgraded = enrich.ClaimBestStubCandidate(ctx, g, spec)
		}
		if upgraded != nil {
			enrich.ConfirmEdgeInStore(ctx, g, upgraded, p.Name())
			result.EdgesConfirmed++
			continue
		}
		enrich.AddSemanticEdge(ctx, g, implNode.ID, iface.ID, basetypes.EdgeImplements, implNode.FilePath, implNode.StartLine, p.Name(), basetypes.OriginLSPDispatch)
		result.EdgesAdded++
	}
	return nil
}

// applyReferenceLocations 将引用查询结果写入图。
// 对每条 LSP reference 返回的位置：
//  1. 检查是否命中调用方自身范围 -> 确认原始边
//  2. 定位该引用所在的容器函数/方法 -> fromNode
//  3. 通过策略层根据目标节点类型分拣正确的 EdgeKind（import=跳过, local=reads, receiver=member_of）
//  4. 策略层可进一步提升 EdgeReferences 为 EdgeCalls
//  5. 若已存在同类边则确认升级，否则创建新边
//
// 【去重规则】
//
//	LSP textDocument/references 不区分调用(calls)和引用(references)，同一位置可能被
//	两个阶段独立处理，产生 calls + references 重复边。由于 calls 的语义精度高于
//	references（调用?引用），若 (from, to) 之间已存在 EdgeCalls 边，则跳过
//	冗余的 references 边。
func (p *Provider) applyReferenceLocations(ctx context.Context, g memstore.ContextStore, locator *nodeLocator, absRoot string, caller *basetypes.Node, edge *basetypes.Edge, target *basetypes.Node, refs []lspclient.Location, result *semtypes.EnrichResult) error {
	if caller == nil || edge == nil || target == nil || result == nil {
		return nil
	}
	lang := target.Language
	if lang == "" && len(p.languages) > 0 {
		lang = p.languages[0]
	}
	st := lspstrategy.Resolve(p.Name(), lang)
	confirmed := false
	for _, ref := range refs {
		refPath := uriToPath(ref.URI, absRoot)
		if refPath == "" {
			continue
		}
		refLine := ref.Range.Start.Line + 1
		if refPath == caller.FilePath && refLine >= caller.StartLine && refLine <= effectiveEndLine(caller) {
			confirmed = true
		}
		if locator == nil {
			continue
		}
		fromNode := locator.matchReferenceContainer(refPath, refLine)
		if fromNode == nil || fromNode.ID == target.ID {
			continue
		}
		// 通过策略层分类引用目标节点，确定正确的关联边类型
		refKind := st.ClassifyReference(lspstrategy.ReferenceContext{
			ProviderName: p.Name(),
			Language:     lang,
			FromNode:     fromNode,
			TargetNode:   target,
			RefPath:      refPath,
			RefLine:      refLine,
		})
		if refKind == "" {
			continue
		}
		// 策略层引用提升：若策略允许且当前为通用引用，则提升为 calls
		if refKind == basetypes.EdgeReferences &&
			st.ShouldPromoteReference(lspstrategy.ReferenceContext{
				ProviderName: p.Name(),
				Language:     lang,
				FromNode:     fromNode,
				TargetNode:   target,
				RefPath:      refPath,
				RefLine:      refLine,
			}) {
			refKind = basetypes.EdgeCalls
		}
		// 去重：若 (from, to) 已存在 EdgeCalls 边，则跳过 references 边
		if refKind == basetypes.EdgeReferences {
			callsEdge, err := enrich.FindMatchingEdge(ctx, g, fromNode.ID, target.ID, basetypes.EdgeCalls)
			if err != nil {
				return fmt.Errorf("find calls edge: %w", err)
			}
			if callsEdge != nil {
				continue
			}
		}
		existing, err := enrich.FindMatchingEdge(ctx, g, fromNode.ID, target.ID, refKind)
		if err != nil {
			return fmt.Errorf("find reference edge: %w", err)
		}
		if existing != nil {
			if basetypes.OriginRank(existing.Origin) < basetypes.OriginRank(basetypes.OriginLSPResolved) {
				enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
				result.EdgesConfirmed++
			}
			continue
		}

		// 逻辑说明：基于LSP语义结果，升级代码关联图中引用边的可信度
		// 1. 解析待匹配目标节点的唯一标识（文件+符号名）
		// 2. 遍历起始节点所有出边，筛选引用类型边，比对是否指向目标符号
		// 3. 若匹配到对应边，且当前边来源可信度低于LSP，则强制升级为LSP来源并标记确认
		// 4. 兜底校验：如果已经存在LSP权威边，则直接跳过，避免重复更新
		// 相关概念：
		//   - Origin：关联边数据来源（文本扫描/AST匹配/LSP语义解析等）
		//   - OriginRank：来源可信度权重，LSPResolved是最高优先级
		//   - UnifiedNodeID：统一节点ID，编码了文件路径+符号名称，用于跨上下文匹配符号
		targetMeta := basetypes.ParseUnifiedNodeID(target.ID)
		edges, err := g.GetOutEdgesContext(ctx, fromNode.ID)
		if err != nil {
			return fmt.Errorf("read reference edges: %w", err)
		}
		for _, e := range edges {
			if e.Kind != refKind || e.Origin == "" {
				continue
			}
			eTo := basetypes.ParseUnifiedNodeID(e.To)
			if eTo.Name == targetMeta.Name && eTo.FilePath == targetMeta.FilePath {
				if basetypes.OriginRank(e.Origin) < basetypes.OriginRank(basetypes.OriginLSPResolved) {
					enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, e, p.Name(), basetypes.OriginLSPResolved)
					result.EdgesConfirmed++
					break
				}
			}
		}
		existing, err = enrich.FindMatchingEdge(ctx, g, fromNode.ID, target.ID, refKind)
		if err != nil {
			return fmt.Errorf("recheck reference edge: %w", err)
		}
		if existing != nil && existing.Origin == basetypes.OriginLSPResolved {
			continue
		}

		// 缺陷修复: 当目标为 UNRS 占位符时,不创建新 UNRS 边
		// 而是尝试解析为已有节点或认领已有 UNRS stub
		if !strings.HasPrefix(target.ID, basetypes.ResolvedNodePrefix) {
			// 目标为 UNRS → 尝试解析为图中已有节点
			if resolved := locator.matchPathRangeName(refPath, refLine, refLine, target.Name); resolved != nil {
				// 双重验证：locator 返回的节点必须也是已解析的（不应再出现 UNRS）
				if !basetypes.IsUnresolvedTarget(resolved.ID) {
					// Remove the original dangling UNRS edge before switching to resolved target
					g.RemoveEdgeContext(ctx, edge.From, edge.To, edge.Kind)
					target = resolved
				}
			} else {
				// 解析失败 → 尝试 ClaimBest 认领图中已有 UNRS stub
				spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
					FromNode: fromNode,
					ToNode:   target,
					Kind:     refKind,
					Line:     refLine,
				})
				upgraded := enrich.ClaimBestStubCandidate(ctx, g, spec)
				if upgraded != nil {
					enrich.ConfirmEdgeInStore(ctx, g, upgraded, p.Name())
					result.EdgesConfirmed++
					result.SemanticUpgrades++
				}
				// 无论认领成功与否,都不创建新的 UNRS 边
				continue
			}
		}

		enrich.AddSemanticEdge(ctx, g, fromNode.ID, target.ID, refKind, refPath, refLine, p.Name(), basetypes.OriginLSPResolved)
		result.EdgesAdded++
	}
	if confirmed {
		enrich.ConfirmEdgeInStore(ctx, g, edge, p.Name())
		result.EdgesConfirmed++
	}
	return nil
}

// hierarchyCallLine 根据调用范围确定目标行号。
func hierarchyCallLine(ranges []lspclient.Range, fallback int) int {
	if len(ranges) == 0 {
		return fallback
	}
	line := ranges[0].Start.Line + 1
	if line <= 0 {
		return fallback
	}
	return line
}

// addOverrideEdges 批量生成子类方法指向父类同名方法的 EdgeOverrides 重写边。
// 通过 EdgeMemberOf 反向查找父类所有方法，仅匹配同名方法。
func addOverrideEdges(ctx context.Context, g memstore.ContextStore, child, parent *basetypes.Node, provider, origin string, result *semtypes.EnrichResult) error {
	if child == nil || parent == nil || child.ID == parent.ID {
		return nil
	}
	parentMethods := map[string]*basetypes.Node{}
	parentEdges, err := g.GetInEdgesContext(ctx, parent.ID)
	if err != nil {
		return fmt.Errorf("read parent member edges: %w", err)
	}
	for _, e := range parentEdges {
		if e.Kind != basetypes.EdgeMemberOf {
			continue
		}
		m, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return fmt.Errorf("read parent method: %w", err)
		}
		if m == nil || m.Kind != basetypes.KindMethod {
			continue
		}
		parentMethods[m.Name] = m
	}
	if len(parentMethods) == 0 {
		return nil
	}
	childEdges, err := g.GetInEdgesContext(ctx, child.ID)
	if err != nil {
		return fmt.Errorf("read child member edges: %w", err)
	}
	for _, e := range childEdges {
		if e.Kind != basetypes.EdgeMemberOf {
			continue
		}
		m, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return fmt.Errorf("read child method: %w", err)
		}
		if m == nil || m.Kind != basetypes.KindMethod {
			continue
		}
		pm, ok := parentMethods[m.Name]
		if !ok || pm.ID == m.ID {
			continue
		}
		existing, err := enrich.FindMatchingEdge(ctx, g, m.ID, pm.ID, basetypes.EdgeOverrides)
		if err != nil {
			return fmt.Errorf("find override edge: %w", err)
		}
		if existing != nil {
			if basetypes.OriginRank(existing.Origin) < basetypes.OriginRank(origin) {
				enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, existing, provider, origin)
				if result != nil {
					result.EdgesConfirmed++
				}
			}
			continue
		}
		enrich.AddSemanticEdge(ctx, g, m.ID, pm.ID, basetypes.EdgeOverrides, m.FilePath, m.StartLine, provider, origin)
		if result != nil {
			result.EdgesAdded++
		}
	}
	return nil
}
