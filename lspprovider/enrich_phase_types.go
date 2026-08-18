package lspprovider

import (
	"context"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/graphread"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/lspstrategy"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// enrichPhaseTypeHierarchy 执行类型层级查询阶段：遍历 type/interface 节点，补充 extends/implements 和 overrides 边。
func (p *Provider) enrichPhaseTypeHierarchy(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, result *semtypes.EnrichResult) {
	// D9: 能力检查 — 不支持 typeHierarchy 的 LSP 直接跳过
	if !p.Supports("textDocument/prepareTypeHierarchy") {
		if p.logger != nil {
			p.logger.Debug("LSP does not support typeHierarchy, skipping phase",
				zap.String("provider", p.Name()))
		}
		return
	}
	for _, n := range graphread.AllNodes(ctx, g) {
		if n.Kind != basetypes.KindType && n.Kind != basetypes.KindInterface {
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
		items, err := p.PrepareTypeHierarchy(absRoot, n.FilePath, n.StartLine-1, col)
		_ = p.ReleaseDoc(handle)
		if err != nil || len(items) == 0 {
			continue
		}
		for _, item := range items {
			supers, _ := p.Supertypes(absRoot, item)
			for _, s := range supers {
				p.linkTypeHierarchy(ctx, g, absRoot, loc, n, s, true, result)
			}
			subs, _ := p.Subtypes(absRoot, item)
			for _, s := range subs {
				p.linkTypeHierarchy(ctx, g, absRoot, loc, n, s, false, result)
			}
		}
	}
}

// linkTypeHierarchy 将单次类型层级结果写入图。
func (p *Provider) linkTypeHierarchy(ctx context.Context, g memstore.ContextStore, absRoot string, loc *nodeLocator, cur *basetypes.Node, other lspclient.TypeHierarchyItem, asSupertype bool, result *semtypes.EnrichResult) {
	if loc == nil || cur == nil || result == nil {
		return
	}
	otherNode := loc.matchTypeHierarchyItem(absRoot, other)
	if otherNode == nil {
		return
	}
	from, to := cur, otherNode
	if !asSupertype {
		from, to = otherNode, cur
	}
	if from.ID == to.ID {
		return
	}
	// 通过策略层确定类型层级关系的边类型（extends/implements）
	lang := cur.Language
	if lang == "" && len(p.languages) > 0 {
		lang = p.languages[0]
	}
	st := lspstrategy.Resolve(p.Name(), lang)
	kind := st.ClassifyTypeRelation(lspstrategy.TypeRelationContext{
		ProviderName: p.Name(),
		Language:     lang,
		FromNode:     from,
		ToNode:       to,
	})
	existing := enrich.FindMatchingEdge(ctx, g, from.ID, to.ID, kind)
	if existing != nil {
		if basetypes.OriginRank(existing.Origin) < basetypes.OriginRank(basetypes.OriginLSPResolved) {
			enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, existing, p.Name(), basetypes.OriginLSPResolved)
			result.EdgesConfirmed++
		}
	} else {
		// 使用策略层构建带 hint 的认领参数（先精确名称，再按行号+名称）
		spec := st.BuildClaimSpec(lspstrategy.ClaimContext{
			FromNode: from,
			ToNode:   to,
			Kind:     kind,
		})
		upgraded := enrich.ClaimBestStubCandidate(ctx, g, spec)
		if upgraded == nil {
			spec.Line = from.StartLine
			upgraded = enrich.ClaimBestStubCandidate(ctx, g, spec)
		}
		if upgraded != nil {
			enrich.ConfirmEdgeInStore(ctx, g, upgraded, p.Name())
			result.EdgesConfirmed++
		} else {
			enrich.AddSemanticEdge(ctx, g, from.ID, to.ID, kind, from.FilePath, from.StartLine, p.Name(), basetypes.OriginLSPResolved)
			result.EdgesAdded++
		}
	}
	addOverrideEdges(ctx, g, from, to, p.Name(), basetypes.OriginLSPDispatch, result)
}
