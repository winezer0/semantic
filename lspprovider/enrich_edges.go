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
)

// enrichMetrics 存储各增强阶段的统计信息。
type enrichMetrics struct {
	hoverOK   int
	hoverErr  int
	hoverNil  int
	typeEmpty int
	enriched  int
}

// applyImplementationLocations persists implementation query results.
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
		if lang == basetypes.LanguageRust {
			if err := p.confirmRustImplementation(ctx, g, rustImplementationMatch{root: absRoot, trait: iface, location: loc}, result); err != nil {
				return err
			}
			continue
		}
		implNode := locator.matchLocation(absRoot, loc)
		if implNode == nil {
			continue
		}
		existing, err := enrich.FindMatchingEdge(ctx, g, implNode.ID, iface.ID, basetypes.EdgeImplements)
		if err != nil {
			return fmt.Errorf("find implementation edge: %w", err)
		}
		if existing != nil {
			if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
				if err := enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name()); err != nil {
					return fmt.Errorf("confirm implementation edge: %w", err)
				}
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
		upgraded, err := enrich.ClaimBestStubCandidate(ctx, g, spec, p.Name(), "")
		if err != nil {
			return fmt.Errorf("claim implementation candidate: %w", err)
		}
		if upgraded == nil {
			spec.Line = implNode.StartLine
			upgraded, err = enrich.ClaimBestStubCandidate(ctx, g, spec, p.Name(), "")
			if err != nil {
				return fmt.Errorf("claim implementation candidate by line: %w", err)
			}
		}
		if upgraded != nil {
			result.EdgesConfirmed++
			continue
		}
		if _, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
			From: implNode.ID, To: iface.ID, Kind: basetypes.EdgeImplements,
			SourceFile: implNode.FilePath, Line: implNode.StartLine,
			Provider: p.Name(), Origin: basetypes.OriginLSPDispatch,
		}); err != nil {
			return fmt.Errorf("persist implementation edge: %w", err)
		}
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
		start, _, err := p.publicPositionsFromLSPRange(absoluteResponsePath(absRoot, refPath), ref.Range)
		if err != nil {
			return fmt.Errorf(mapLSPReferenceRangeError, refPath, err)
		}
		refLine, refCol := start.Line, start.Column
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
		location := enrich.EdgeLocationMatch{
			From: fromNode.ID, To: target.ID, SourceFile: refPath, Line: refLine, SourceCol: &refCol,
		}
		// Suppress a generic reference only when the same occurrence already has a call edge.
		if refKind == basetypes.EdgeReferences {
			location.Kind = basetypes.EdgeCalls
			callsEdge, err := enrich.FindMatchingEdgeAt(ctx, g, location)
			if err != nil {
				return fmt.Errorf("find calls edge: %w", err)
			}
			if callsEdge != nil {
				continue
			}
		}
		location.Kind = refKind
		existing, err := enrich.FindMatchingEdgeAt(ctx, g, location)
		if err != nil {
			return fmt.Errorf("find reference edge: %w", err)
		}
		if existing != nil {
			if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
				if err := enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name()); err != nil {
					return fmt.Errorf("confirm reference edge: %w", err)
				}
				result.EdgesConfirmed++
			}
			continue
		}

		// 逻辑说明：基于LSP语义结果，升级代码关联图中引用边的可信度
		// 1. 解析待匹配目标节点的唯一标识（文件+符号名）
		// 2. 遍历起始节点所有出边，筛选引用类型边，比对是否指向目标符号
		// 3. 若匹配到对应边，且当前边来源可信度低于LSP，则强制升级为LSP来源并标记确认
		// 4. Skip duplicate updates when an authoritative LSP edge already exists.
		// Origin records the resolution source, and UnifiedNodeID encodes the file
		// path and symbol name used for cross-context symbol matching.
		targetInfo := pathmatch.NodeInfoFromNode(target)
		edges, err := g.GetOutEdgesContext(ctx, fromNode.ID)
		if err != nil {
			return fmt.Errorf("read reference edges: %w", err)
		}
		for _, e := range edges {
			if e.Kind != refKind || e.Origin == "" {
				continue
			}
			eTo, err := enrich.ReadEdgeTargetInfo(ctx, g, e)
			if err != nil {
				return fmt.Errorf("read reference edge target: %w", err)
			}
			if pathmatch.SameSymbolLocation(eTo, targetInfo, false) {
				if basetypes.OriginScore(e.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
					if err := enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, e, p.Name(), basetypes.OriginLSPResolved); err != nil {
						return fmt.Errorf("confirm matching reference edge: %w", err)
					}
					result.EdgesConfirmed++
					break
				}
			}
		}
		existing, err = enrich.FindMatchingEdgeAt(ctx, g, location)
		if err != nil {
			return fmt.Errorf("recheck reference edge: %w", err)
		}
		if existing != nil && existing.Origin == basetypes.OriginLSPResolved {
			continue
		}

		// 缺陷修复: 当目标为 UNRS 占位符时,不创建新 UNRS 边
		// 而是尝试解析为已有节点或认领已有 UNRS stub
		replaceUnresolved := false
		if !basetypes.IsResolvedTarget(target.ID) && !target.HasNativeIdentity() {
			// 目标为 UNRS → 尝试解析为图中已有节点
			if resolved := locator.matchPathRangeName(refPath, refLine, refLine, target.Name); resolved != nil {
				// 双重验证：locator 返回的节点必须也是已解析的（不应再出现 UNRS）
				if !basetypes.IsUnresolvedTarget(resolved.ID) {
					target = resolved
					replaceUnresolved = true
				}
			} else {
				// 解析失败 → 尝试 ClaimBest 认领图中已有 UNRS stub
				spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
					FromNode: fromNode,
					ToNode:   target,
					Kind:     refKind,
					Line:     refLine,
				})
				upgraded, err := enrich.ClaimBestStubCandidate(ctx, g, spec, p.Name(), "")
				if err != nil {
					return fmt.Errorf("claim reference candidate: %w", err)
				}
				if upgraded != nil {
					result.EdgesConfirmed++
					result.SemanticUpgrades++
				}
				// 无论认领成功与否,都不创建新的 UNRS 边
				continue
			}
		}

		edgeSpec := enrich.SemanticEdgeSpec{
			From: fromNode.ID, To: target.ID, Kind: refKind,
			SourceFile: refPath, Line: refLine, SourceCol: &refCol,
			Provider: p.Name(), Origin: basetypes.OriginLSPResolved,
		}
		if replaceUnresolved {
			if _, err := enrich.ReplaceSemanticEdge(ctx, g, edge, []enrich.SemanticEdgeSpec{edgeSpec}); err != nil {
				return fmt.Errorf("replace unresolved reference edge: %w", err)
			}
		} else if _, err := enrich.AddSemanticEdge(ctx, g, edgeSpec); err != nil {
			return fmt.Errorf("persist reference edge: %w", err)
		}
		result.EdgesAdded++
	}
	if confirmed {
		if err := enrich.ConfirmEdgeInStore(ctx, g, edge, p.Name()); err != nil {
			return fmt.Errorf("confirm input edge: %w", err)
		}
		result.EdgesConfirmed++
	}
	return nil
}

// hierarchyCallLocation maps the first LSP range against its exact source snapshot.
func hierarchyCallLocation(ranges []lspclient.Range, fallback int, coordinates *basetypes.SourceCoordinateMap, encoding basetypes.SourcePositionEncoding) (int, *int, error) {
	if len(ranges) == 0 {
		return fallback, nil, nil
	}
	if coordinates == nil {
		return fallback, nil, errDocumentSnapshotMismatch
	}
	start, err := coordinates.PublicPositionFromEncodedPosition(ranges[0].Start.Line, ranges[0].Start.Character, encoding)
	if err != nil {
		return fallback, nil, fmt.Errorf(convertLSPCallRangeStartError, err)
	}
	end, err := coordinates.PublicPositionFromEncodedPosition(ranges[0].End.Line, ranges[0].End.Character, encoding)
	if err != nil {
		return fallback, nil, fmt.Errorf(convertLSPCallRangeEndError, err)
	}
	if end.Line < start.Line || (end.Line == start.Line && end.Column < start.Column) {
		return fallback, nil, fmt.Errorf(invalidReversedLSPCallRangeError, start.Line, start.Column, end.Line, end.Column)
	}
	return start.Line, &start.Column, nil
}
