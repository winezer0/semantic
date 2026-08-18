package lspprovider

import (
	"context"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/graphread"
	"github.com/winezer0/semantic/semtypes"
)

// enrichPhaseImpl 执行实现关系查询阶段：遍历所有接口类型节点，查询 LSP implementations 并写入 implements 边。
func (p *Provider) enrichPhaseImpl(ctx context.Context, g memstore.ContextStore, loc *nodeLocator, absRoot string, result *semtypes.EnrichResult) {
	for _, n := range graphread.AllNodes(ctx, g) {
		if n == nil || n.Kind != basetypes.KindInterface || !p.languageMatches(n.Language) {
			continue
		}
		handle, err := p.AcquireDoc(absRoot, n.FilePath)
		if err != nil {
			continue
		}
		src := p.GetSource(absRoot, n.FilePath)
		col := identifierColumn(src, n.StartLine, n.Name, n.StartCol)
		impls, err := p.FindImplementations(absRoot, n.FilePath, n.StartLine-1, col)
		_ = p.ReleaseDoc(handle)
		if err != nil || len(impls) == 0 {
			continue
		}
		p.applyImplementationLocations(ctx, g, absRoot, loc, n, impls, result)
	}
}
