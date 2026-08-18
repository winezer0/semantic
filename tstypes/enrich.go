package tstypes

import (
	"context"

	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// newEnrichResult 创建并初始化一个EnrichResult实例，填充Provider名称和主语言标识
func (p *Provider) newEnrichResult() *semtypes.EnrichResult {
	return &semtypes.EnrichResult{
		Provider: p.Name(),
		Language: p.spec.Languages[0],
	}
}

// enrichWithLock 在全局图锁保护下执行富化流程：锁定 → apply → 刷入 → 统计覆盖率。
// 此方法封装了EnrichRepo和EnrichFile共享的串行写入逻辑，避免两处重复。
func (p *Provider) enrichWithLock(ctx context.Context, g memstore.ContextStore, facts []*fileFacts, res *semtypes.EnrichResult) error {
	release, err := g.AcquireResolution(ctx)
	if err != nil {
		res.Diagnostics = append(res.Diagnostics, err.Error())
		return nil
	}
	defer release()

	ap := newApplier(ctx, g, p.spec, p.Name())
	if err := ap.applyAll(facts, res); err != nil {
		return err
	}
	ap.flush()

	analyzed := make(map[string]bool, len(facts))
	for _, f := range facts {
		analyzed[f.file] = true
	}
	p.countCoverage(ctx, g, analyzed, res)
	return nil
}
