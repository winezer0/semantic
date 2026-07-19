package semmgr

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/parser/basetypes"
	memstore2 "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// EnrichAll 调度所有可用语义服务，对代码关系图执行全量语义增强
// 同一门编程语言只会执行优先级最高的可用服务
//
// 主服务层：注册的所有 Provider（SCIP、go-types、LSP 等）
// selectProviders() 按语言选出单一最高优先级服务，互斥执行；
// 补充服务层：不参与互斥竞争，所有满足条件的补充服务全部执行；
// 执行顺序放在所有主服务之后；
// 数据特性：AST 解析精度弱于编译器 / LSP，生成的边不会覆盖已有的 EXTRACTED 高可信关系，仅做补充兜底。
func (m *Manager) EnrichAll(g memstore2.Store, roots map[string]string) ([]*semtypes.EnrichResult, error) {
	if !m.config.Enabled {
		return nil, nil
	}

	// 构建映射：编程语言 -> 对应筛选后的最优服务（按配置优先级排序）
	// 这里包含通过 RegisterProvider 提前注册的 SCIP、go 类型分析、LSP 等所有服务
	langProviders := m.selectProviders()

	var results []*semtypes.EnrichResult

	// 遍历各语言对应的最优服务，执行语义增强
	for lang, provider := range langProviders {
		if !provider.Available() {
			m.logger.Debug("semantic provider unavailable, skipping",
				zap.String("provider", provider.Name()),
				zap.String("language", lang),
			)
			continue
		}

		results = m.runEnrichForProvider(g, roots, lang, provider, results)
	}

	// 最后执行补充型语义服务（SupplementalProvider），不参与语言优先级竞争
	for _, p := range m.providers {
		// 必须同时是补充服务、服务可用、配置未禁用，才会执行
		if !semtypes.IsSupplemental(p) || !p.Available() || m.providerDisabled(p.Name()) {
			continue
		}
		langs := p.Languages()
		if len(langs) == 0 {
			continue
		}
		results = m.runEnrichForProvider(g, roots, langs[0], p, results)
	}

	return results, nil
}

// EnrichAllWithData 从节点与边切片创建 MemoryStore，并复用 EnrichAll 执行语义增强。
// 供外部用户直接传入图数据而无需自行实现 Store。
func (m *Manager) EnrichAllWithData(nodes []*basetypes.Node, edges []*basetypes.Edge, roots map[string]string) ([]*semtypes.EnrichResult, error) {
	g := memstore2.NewMemoryStore(nodes, edges)
	return m.EnrichAll(g, roots)
}

// runEnrichForProvider 针对单个语义服务，遍历所有代码仓库根目录执行语义解析，并收集执行结果。
// 抽离为独立函数是为了让 EnrichAll 中两类服务（提前注册内置服务、LSP路由托管服务）
// 复用同一套日志打印、lastResults 结果缓存逻辑，消除重复代码。
func (m *Manager) runEnrichForProvider(g memstore2.Store, roots map[string]string, lang string, provider semtypes.Provider, results []*semtypes.EnrichResult) []*semtypes.EnrichResult {
	// 遍历全部待处理仓库
	for repoName, repoRoot := range roots {
		start := time.Now()

		// 检查该 root 下是否有匹配 Provider 语言的图节点，无则跳过
		if !m.hasLanguageInRepo(g, provider, repoRoot) {
			m.logger.Debug("semantic enrichment skipped — no matching language files in repo",
				zap.String("provider", provider.Name()),
				zap.String("language", lang),
				zap.String("repo", repoName),
			)
			continue
		}

		m.logger.Info("semantic enrichment starting",
			zap.String("provider", provider.Name()),
			zap.String("language", lang),
			zap.String("repo", repoName),
		)

		// repoName 是 roots 映射的键；多仓库模式下该值携带仓库前缀标识
		// MultiIndexer 使用仓库前缀作为 roots 的索引；单仓库索引器会传入自身 PkgName()
		// 实现 RepoScopedProvider 接口的服务会依靠该前缀限定文件范围，仅处理当前仓库源码
		var result *semtypes.EnrichResult
		var err error
		// 类型断言：判断当前服务是否实现了多仓库隔离接口 RepoScopedProvider
		if rsp, ok := provider.(semtypes.RepoScopedProvider); ok {
			result, err = rsp.EnrichRepo(g, repoName, repoRoot)
		} else {
			// 普通服务：仅传入仓库根目录，不区分多仓库隔离
			result, err = provider.Enrich(g, repoRoot)
		}
		if err != nil {
			m.logger.Warn("semantic enrichment failed",
				zap.String("provider", provider.Name()),
				zap.String("language", lang),
				zap.Error(err),
			)
			continue
		}

		if result != nil {
			result.DurationMs = time.Since(start).Milliseconds()
			results = append(results, result)

			m.mu.Lock()
			m.lastResults[provider.Name()] = result
			m.mu.Unlock()

			m.logger.Info("semantic enrichment complete",
				zap.String("provider", provider.Name()),
				zap.String("language", lang),
				zap.Int("confirmed", result.EdgesConfirmed),     // 确认生效的可信关联边数量
				zap.Int("added", result.EdgesAdded),             // 本次新增代码关联边
				zap.Int("refuted", result.EdgesRefuted),         // 本次剔除的误判脏边
				zap.Int("nodes_enriched", result.NodesEnriched), // 补充语义元数据的代码节点总数
				zap.Float64("coverage", result.CoveragePercent), // 代码语义覆盖率百分比
				zap.Int64("duration_ms", result.DurationMs),
			)
		}
	}
	return results
}

// EnrichFile 针对单个文件变更执行增量语义增强（文件监听自动触发）
func (m *Manager) EnrichFile(g memstore2.Store, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// 全局语义增强总开关关闭 | 未开启监听自动增强，则直接返回不处理
	if !m.config.Enabled {
		return nil, nil
	}

	// 获取各语言对应的最优主服务（内置注册类SCIP/go-types等）
	langProviders := m.selectProviders()

	// 通过文件关联的代码节点判断该文件所属编程语言
	nodes := g.GetFileNodes(filePath)
	if len(nodes) == 0 {
		return nil, nil
	}
	lang := nodes[0].Language

	var primary *semtypes.EnrichResult
	var primaryErr error
	// 如果该语言存在可用主服务，执行单文件增量解析
	if provider, ok := langProviders[lang]; ok && provider.Available() {
		primary, primaryErr = provider.EnrichFile(g, repoRoot, filePath)
	}
	// 执行适配该语言的补充型服务（和 EnrichAll 规则一致：不参与优先级竞争，全部附加执行）
	for _, p := range m.providers {
		// 过滤条件：非补充服务 / 服务不可用 / 配置手动禁用，直接跳过
		if !semtypes.IsSupplemental(p) || !p.Available() || m.providerDisabled(p.Name()) {
			continue
		}
		for _, l := range p.Languages() {
			if l != lang {
				continue
			}
			res, err := p.EnrichFile(g, repoRoot, filePath)
			if err != nil {
				m.logger.Debug("supplemental incremental enrichment failed",
					zap.String("provider", p.Name()),
					zap.String("file", filePath),
					zap.Error(err),
				)
				break
			}
			if primary == nil {
				primary = res
				primaryErr = nil
			}
			break
		}
	}

	return primary, primaryErr
}

// hasLanguageInRepo 检查图中是否存在归属于 repoRoot 且语言匹配 Provider 的节点。
// 通过 AllNodes 全量扫描，以语言匹配 + FilePath 路径拼接前缀判定归属。
// 用于在语义增强前快速跳过不相关的仓库，避免无效拉起 SCIP/LSP 子进程。
// 空图（零节点）不作过滤，由 Provider 自行判断。
func (m *Manager) hasLanguageInRepo(g memstore2.Store, provider semtypes.Provider, repoRoot string) bool {
	providerLangs := provider.Languages()
	if len(providerLangs) == 0 {
		return false
	}
	langSet := make(map[string]bool, len(providerLangs))
	for _, l := range providerLangs {
		langSet[strings.ToLower(l)] = true
	}

	normRoot := filepath.Clean(repoRoot) + string(filepath.Separator)
	nodes := g.AllNodes()
	if len(nodes) == 0 {
		// 空图：无节点信息做判断，放行由 Provider 自行处理
		return true
	}
	for _, n := range nodes {
		if !langSet[strings.ToLower(n.Language)] {
			continue
		}
		abs := n.FilePath
		if !filepath.IsAbs(abs) {
			// 统一使用正斜杠再 FromSlash，确保跨平台兼容
			abs = filepath.Join(repoRoot, filepath.FromSlash(filepath.Clean(abs)))
		}
		cleaned := filepath.Clean(abs)
		if strings.HasPrefix(cleaned, normRoot) {
			return true
		}
		// 回退：如果 FilePath 是相对于 repoRoot 的路径但包含 ../ 导致越界，
		// 尝试直接将清理后的 FilePath 拼接到 normRoot 下
		if !filepath.IsAbs(n.FilePath) {
			relClean := filepath.Clean(filepath.FromSlash(n.FilePath))
			// 去除开头的 ../ 成分，取纯相对部分
			for strings.HasPrefix(relClean, "..") || strings.HasPrefix(relClean, ".\\") || strings.HasPrefix(relClean, "../") {
				if idx := strings.IndexAny(relClean, "/\\"); idx >= 0 {
					relClean = relClean[idx+1:]
				} else {
					relClean = ""
					break
				}
			}
			if relClean != "" {
				abs2 := filepath.Join(repoRoot, relClean)
				if strings.HasPrefix(filepath.Clean(abs2), normRoot) {
					return true
				}
			}
		}
	}
	return false
}
