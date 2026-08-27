// Package tstypes 实现一套进程内、无需LSP依赖的语义分析服务，基于通用tree-sitter抽象语法树构建
// 统一执行引擎会为每个文件构建作用域图（参数、局部变量、字段、导入），绑定显式声明类型与构造函数推导类型，
// 并在局部赋值间传递类型信息（轻度单赋值规则：若变量被重新赋值为不同类型，则该变量类型降级为未知）。
// 同时解析带接收者的方法调用、类继承/实现关系，并与图存储中已存在的符号节点完成匹配。
// 各语言适配配置LangSpec，用来适配每种语法树独有的节点结构。
//
// 数据来源说明：本包所有解析结果均来自tree-sitter语法树，并非编译器校验结果，
// 因此生成的关联边来源标记为OriginASTResolved（不会使用ConfirmEdge的lsp_*可信度等级），
// 元数据Meta[basetypes.MetaSemanticSource]记录对应语言驱动名称（java-types、python-types等）。
// 若引擎无法找到可靠图证据支撑解析（接收者存在歧义、类型名称无法解析、存在同名重载方法），会直接跳过该记录，不会模糊猜测；
// 宁可缺失一条关联边，也绝不生成错误关联边。
package tstypes

import (
	"context"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes/langspec"
	"log/slog"
	"runtime"
	"sync"
	"time"
)

// Provider 基于LangSpec实现semantic.Provider语义分析接口
// 纯进程内运行，不依赖外部子进程：Available恒为true，Close是空实现无操作
// 定位为补充型语义服务，不会与LSP/SCIP等主语义处理器竞争；管理器会在主处理器执行完成后额外执行本服务
// 本服务仅生成AST可信度的关联边，编译器级别的高可信度边不会被本服务覆盖降级
type Provider struct {
	spec   *langspec.LangSpec
	logger *slog.Logger
}

// NewProvider 使用指定语言规则配置与日志器创建语义分析Provider实例；日志器为空时使用无日志空实现
func NewProvider(spec *langspec.LangSpec, logger *slog.Logger) *Provider {
	if logger == nil {
		logger = logging.Nop()
	}
	return &Provider{spec: spec, logger: logging.Normalize(logger)}
}

// Name 返回当前语义提供者唯一标识名称，对应LangSpec.ProviderName
func (p *Provider) Name() string { return p.spec.ProviderName }

// Languages 返回当前Provider支持的全部语言标识列表
func (p *Provider) Languages() []string { return p.spec.Languages }

// Available 进程内解析器永远可用，固定返回true
func (p *Provider) Available() bool { return true }

// HealthCheck 进程序内解析器无外部依赖，永远通过
// absRoot 被忽略（TSTypes 不需要项目上下文文件验证）
func (p *Provider) HealthCheck(absRoot string) error { return nil }

// Close 关闭接口空实现，无需释放资源，固定返回nil
func (p *Provider) Close() error { return nil }

// Supplemental 标记该提供者为补充型语义服务，管理器会在主语义处理器执行后额外执行本服务
func (p *Provider) Supplemental() bool { return true }

// Enrich 单仓库无仓库前缀场景的全仓库解析入口，内部调用EnrichRepo并传入空 repoPrefix
func (p *Provider) Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	return p.EnrichRepo(ctx, g, "", repoRoot)
}

// EnrichRepo 多仓库/单仓库全量解析入口：多协程并发解析目标仓库下所有匹配语言文件，单协程串行落地修改图存储
func (p *Provider) EnrichRepo(ctx context.Context, g memstore.ContextStore, repoPrefix, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()
	res := p.newEnrichResult()
	files := languageFiles(ctx, g, p.spec, repoPrefix, repoRoot)
	if len(files) > 0 {
		all := p.parseFiles(ctx, files)
		if err := p.enrichWithLock(ctx, g, all, res); err != nil {
			return nil, err
		}
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

// EnrichFile 增量单文件解析入口，仅处理单个变更文件；文件路径为带仓库前缀的全局唯一图主键，自动绑定所属仓库
func (p *Provider) EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	start := time.Now()
	res := p.newEnrichResult()
	var fileNode *basetypes.Node
	nodes, _ := g.GetFileNodesContext(ctx, filePath)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile {
			fileNode = n
			break
		}
	}
	if fileNode == nil || !p.spec.Handles(fileNode.Language) {
		res.DurationMs = time.Since(start).Milliseconds()
		return res, nil
	}
	ref, ok := fileRefFor(fileNode, repoRoot)
	if !ok {
		res.DurationMs = time.Since(start).Milliseconds()
		return res, nil
	}
	facts, err := analyzeFile(p.spec, ref)
	if err != nil {
		return nil, err
	}
	if facts != nil {
		if err := p.enrichWithLock(ctx, g, []*fileFacts{facts}, res); err != nil {
			return nil, err
		}
	}
	res.DurationMs = time.Since(start).Milliseconds()
	return res, nil
}

// parseFiles 启动有限工作池并发解析文件列表，收集全部fileFacts后返回
func (p *Provider) parseFiles(ctx context.Context, files []fileRef) []*fileFacts {
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers > len(files) {
		workers = len(files)
	}
	jobs := make(chan fileRef)
	factsCh := make(chan *fileFacts, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ref := range jobs {
				facts, err := analyzeFile(p.spec, ref)
				if err != nil {
					p.logger.DebugContext(ctx, "tstypes: file parse failed",
						slog.String("provider", p.Name()),
						slog.String("file", ref.node.FilePath),
						slog.Any("error", err))
					continue
				}
				if facts != nil {
					factsCh <- facts
				}
			}
		}()
	}
	go func() {
		for _, ref := range files {
			jobs <- ref
		}
		close(jobs)
		wg.Wait()
		close(factsCh)
	}()
	var all []*fileFacts
	for facts := range factsCh {
		all = append(all, facts)
	}
	return all
}

// countCoverage 统计语义覆盖率指标：统计该语言全部符号总数、本次解析文件覆盖的符号数，计算覆盖率百分比写入EnrichResult
func (p *Provider) countCoverage(ctx context.Context, g memstore.ContextStore, analyzed map[string]bool, res *semtypes.EnrichResult) {
	langs := make(map[string]bool, len(p.spec.Languages))
	for _, l := range p.spec.Languages {
		langs[l] = true
	}
	nodes, _ := g.AllNodesContext(ctx)
	for _, n := range nodes {
		if !langs[n.Language] || n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		res.SymbolsTotal++
		if analyzed[n.FilePath] {
			res.SymbolsCovered++
		}
	}
	if res.SymbolsTotal > 0 {
		res.CoveragePercent = float64(res.SymbolsCovered) / float64(res.SymbolsTotal) * 100
	}
}
