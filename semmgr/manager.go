package semmgr

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/lspresolver"
	"github.com/winezer0/semantic/scip"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes"
	"go.uber.org/zap"
)

// Manager 负责统筹管理多个语义服务，并统一调度执行语义增强流程
type Manager struct {
	// 所有已注册的语义服务实例列表
	providers []semtypes.Provider
	// 语义增强层全局配置
	config semtypes.Config
	// 日志记录器
	logger *zap.Logger

	// 读写互斥锁，保护并发读写内部状态
	mu sync.RWMutex
	// 缓存各服务上一轮语义增强结果
	// key：服务名称，value：对应服务上次输出的增强结果
	lastResults map[string]*semtypes.EnrichResult
	// healthCache 缓存注册时 HealthCheck() 的结果，用于 Stats() 展示真实可用性
	// key：服务名称，value：nil 表示健康，非 nil 为错误信息
	// 仅在 RegisterProvider 中写入，Stats/HasProviders 中读取
	healthCache map[string]error
}

// NewManager 根据配置创建语义增强管理器实例
// 内部会依据配置注册各类语义服务、探测服务可用性，并打印初始化日志
func NewManager(cfg semtypes.Config, logger *zap.Logger) *Manager {
	m := &Manager{
		config:      cfg,
		logger:      logger,
		lastResults: make(map[string]*semtypes.EnrichResult),
		healthCache: make(map[string]error),
	}
	return m
}

// RegisterProvider 向管理器注册一个语义解析服务
func (m *Manager) RegisterProvider(p semtypes.Provider) {
	m.providers = append(m.providers, p)

	// 执行深度可用性检测并缓存结果
	healthErr := p.HealthCheck("")
	healthOK := healthErr == nil
	m.healthCache[p.Name()] = healthErr

	// 打印注册成功日志，携带关键信息：服务名、支持语言、快速检测、深度检测
	m.logger.Info("semantic provider registered",
		zap.String("name", p.Name()),
		zap.Strings("languages", p.Languages()),
		zap.Bool("available", p.Available()),
		zap.Bool("health_ok", healthOK),
	)
	if healthErr != nil {
		m.logger.Warn("semantic provider health check failed",
			zap.String("name", p.Name()),
			zap.Error(healthErr),
		)
	}
}

// Config 返回当前生效的语义增强配置（只读）。
func (m *Manager) Config() semtypes.Config { return m.config }

// DisableLSP 在运行时将所有 LSP Provider 标记为禁用，
// 使后续 EnrichAll 调用跳过 LSP 语义服务。
// 用于 EnableLSP=false 场景下阻止 EnrichAll 意外拉起 LSP 子进程。
func (m *Manager) DisableLSP() {
	for i := range m.config.LSP {
		m.config.LSP[i].Enabled = false
	}
}

// providerDisabled 判断配置文件中是否显式将指定服务配置为 enabled: false
// 补充型服务的执行循环会调用此方法做校验（补充服务不会经过 selectProviders 的配置过滤逻辑）
//
// 普通主服务会经过 selectProviders，内部会过滤掉 Enabled=false 的服务；
// 补充服务不走 selectProviders 筛选逻辑，因此在执行前单独调用本函数判断是否被用户手动关闭。
func (m *Manager) providerDisabled(name string) bool {
	for _, pc := range m.config.TSTypes {
		if pc.Name == name {
			return !pc.Enabled
		}
	}
	for _, pc := range m.config.GoAnalysis {
		if pc.Name == name {
			return !pc.Enabled
		}
	}
	for _, pc := range m.config.SCIP {
		if pc.Name == name {
			return !pc.Enabled
		}
	}
	for _, pc := range m.config.LSP {
		if pc.Name == name {
			return !pc.Enabled
		}
	}
	return false
}

// configPriorityFor 获取用户在配置文件中自定义的服务优先级（如有）
// 作用：.gortex.yaml 中配置的优先级会覆盖 LSP 服务内置默认优先级
func (m *Manager) configPriorityFor(name string) (int, bool) {
	for _, pc := range m.config.TSTypes {
		if pc.Name == name && pc.Enabled {
			return pc.Priority, true
		}
	}
	for _, pc := range m.config.GoAnalysis {
		if pc.Name == name && pc.Enabled {
			return pc.Priority, true
		}
	}
	for _, pc := range m.config.SCIP {
		if pc.Name == name && pc.Enabled {
			return pc.Priority, true
		}
	}
	for _, pc := range m.config.LSP {
		if pc.Name == name && pc.Enabled {
			return pc.Priority, true
		}
	}
	return 0, false
}

// selectProviders 按编程语言筛选出每种语言下优先级最高且可用的标准语义服务（非补充型）
// 返回映射：语言名称 → 该语言最优服务实例
func (m *Manager) selectProviders() map[string]semtypes.Provider {
	// 第一步：将配置文件里所有服务商配置存入映射，方便快速读取开关与优先级
	type configEntry struct {
		name     string // 服务名
		priority int    // 用户自定义优先级
		enabled  bool   // 配置中是否启用
	}
	configMap := make(map[string]configEntry)
	collectConfig := func(name string, priority int, enabled bool) {
		if name == "" {
			return
		}
		configMap[name] = configEntry{name: name, priority: priority, enabled: enabled}
	}
	for _, pc := range m.config.TSTypes {
		collectConfig(pc.Name, pc.Priority, pc.Enabled)
	}
	for _, pc := range m.config.GoAnalysis {
		collectConfig(pc.Name, pc.Priority, pc.Enabled)
	}
	for _, pc := range m.config.SCIP {
		collectConfig(pc.Name, pc.Priority, pc.Enabled)
	}
	for _, pc := range m.config.LSP {
		collectConfig(pc.Name, pc.Priority, pc.Enabled)
	}

	// 第二步：按语言分组，存储每个候选服务+对应优先级
	type langCandidate struct {
		provider semtypes.Provider // 服务实例
		priority int               // 生效优先级数值
	}
	langCandidates := make(map[string][]langCandidate)

	for _, p := range m.providers {
		// 补充型服务直接跳过，不参与语言优先级竞争
		if semtypes.IsSupplemental(p) {
			continue
		}
		// 如果配置存在且显式关闭该服务，直接过滤
		ce, ok := configMap[p.Name()]
		if ok && !ce.enabled {
			continue
		}
		// 默认兜底优先级99（数值越大优先级越低）
		priority := 99
		if ok {
			priority = ce.priority
		}
		// 将当前服务加入它支持的每一种语言的候选列表
		for _, lang := range p.Languages() {
			langCandidates[lang] = append(langCandidates[lang], langCandidate{
				provider: p,
				priority: priority,
			})
		}
	}

	// 第三步：每种语言从候选列表选出优先级最高（数字最小）的服务
	result := make(map[string]semtypes.Provider)
	for lang, candidates := range langCandidates {
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].priority < candidates[j].priority
		})
		result[lang] = candidates[0].provider
	}

	return result
}

// Stats 获取当前所有语义服务的运行状态
// 状态：Available() 为 true 标记 ready，否则 unavailable。
func (m *Manager) Stats() []semtypes.ProviderStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var statuses []semtypes.ProviderStatus
	for _, p := range m.providers {
		for _, lang := range p.Languages() {
			status := "unavailable"
			var healthErrStr string
			if p.Available() {
				if err, ok := m.healthCache[p.Name()]; ok && err != nil {
					status = "error"
					healthErrStr = err.Error()
				} else {
					status = "ready"
				}
			}

			ps := semtypes.ProviderStatus{
				Name:        p.Name(),
				Language:    lang,
				Status:      status,
				HealthError: healthErrStr,
			}

			if lr, ok := m.lastResults[p.Name()]; ok {
				ps.CoveragePercent = lr.CoveragePercent
				ps.LastResult = lr
			}

			statuses = append(statuses, ps)
		}
	}
	return statuses
}

// Close 关闭所有语义服务
func (m *Manager) Close() error {
	var errs []error
	for _, p := range m.providers {
		if err := p.Close(); err != nil {
			errs = append(errs, fmt.Errorf("closing %s: %w", p.Name(), err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("semantic manager close errors: %v", errs)
	}
	return nil
}

// Enabled 判断全局语义增强总开关是否开启
func (m *Manager) Enabled() bool {
	return m.config.Enabled
}

// HasProviders 判断当前是否存在任意可用的语义服务
func (m *Manager) HasProviders() bool {
	for _, p := range m.providers {
		if !p.Available() {
			continue
		}
		if err, ok := m.healthCache[p.Name()]; ok && err != nil {
			continue
		}
		return true
	}
	return false
}

// AllProviders 返回原始未过滤的全部已注册内置服务列表
func (m *Manager) AllProviders() []semtypes.Provider {
	// 创建等长切片并拷贝原数据，防止外部修改返回切片影响内部 m.providers
	out := make([]semtypes.Provider, len(m.providers))
	copy(out, m.providers)
	return out
}

// ProviderForLanguage 根据语言标识获取该语言优先级最高的已注册内置服务，无匹配则返回 nil
// 返回的服务和 selectProviders 筛选、EnrichAll 实际执行的主服务是同一个
func (m *Manager) ProviderForLanguage(lang string) semtypes.Provider {
	if !m.config.Enabled {
		return nil
	}
	candidates := m.selectProviders()
	return candidates[lang]
}

// DefaultConfig 返回合并所有内置 Provider 包默认值的语义增强配置。
// 调用方在此基础之上覆盖自定义配置后，传给 NewManager + RegisterBuiltinProviders。
func DefaultConfig() semtypes.Config {
	return semtypes.Config{
		Enabled:        true,
		TimeoutSeconds: 120,
		TSTypes:        tstypes.DefaultConfigs(),
		GoAnalysis:     goanalysis.DefaultConfigs(),
		SCIP:           scip.DefaultConfigs(),
		LSP:            lspprovider.DefaultLSPConfigs(),
	}
}

// RegisterBuiltinProviders 根据当前 Config 注册全部内置语义 Provider。
//
// 由统一的 NewProviderFromConfig 模式驱动：
//
//	Layer 1 — tstypes     for _, tc := range cfg.TSTypes    { tstypes.NewProviderFromConfig(tc, logger) }
//	Layer 2 — goanalysis  for _, gc := range cfg.GoAnalysis { goanalysis.NewProviderFromConfig(gc, logger) }
//	Layer 3 — scip         for _, sc := range cfg.SCIP       { scip.NewProviderFromConfig(sc, timeout, logger) }
//	Layer 4 — lsp          直接注册 LSP Provider，不再通过 Router
//
// 典型用法：
//
//	mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)
//	mgr.RegisterBuiltinProviders()
func (m *Manager) RegisterBuiltinProviders() {
	logger := m.logger
	if logger == nil {
		logger = zap.NewNop()
	}

	// Layer 1: 进程内类型解析器
	for _, tc := range m.config.TSTypes {
		if p := tstypes.NewProviderFromConfig(&tc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}

	// Layer 2: go/types 编译器级 Go Provider
	for _, gc := range m.config.GoAnalysis {
		if p := goanalysis.NewProviderFromConfig(&gc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}

	// Layer 3: SCIP 离线索引器
	for _, sc := range m.config.SCIP {
		if p := scip.NewProviderFromConfig(&sc, m.config.TimeoutSeconds, logger); p != nil {
			m.RegisterProvider(p)
		}
	}

	// Layer 4: 直接注册 LSP Provider，不再通过 Router
	lspprovider.RefreshSpecIndexes(m.config.LSP)
	for _, lc := range m.config.LSP {
		if p := lspprovider.NewProviderFromConfig(&lc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}
}

// GoAnalysisProvider 返回 go/types 编译器级 Go Provider 实例。
// 遍历已注册的 Provider 列表，通过类型断言查找 *goanalysis.Provider。
func (m *Manager) GoAnalysisProvider() *goanalysis.Provider {
	for _, p := range m.providers {
		if gp, ok := p.(*goanalysis.Provider); ok {
			return gp
		}
	}
	return nil
}

// LSPProvider 返回第一个可用的 LSP Provider 实例。
func (m *Manager) LSPProvider() *lspprovider.Provider {
	for _, p := range m.providers {
		if lp, ok := p.(*lspprovider.Provider); ok && lp.Available() {
			return lp
		}
	}
	return nil
}

// BuildLSPHelper 为 resolver 构建 LSPHelper 实例。
// 使用已注册的 LSP Provider，避免重复初始化。
func (m *Manager) BuildLSPHelper(workspaceRoot, repoPrefix string) semtypes.LSPHelper {
	lp := m.LSPProvider()
	if lp == nil {
		m.logger.Debug("no available LSP provider for resolver helper")
		return nil
	}

	helper := lspresolver.NewResolverHelper(lp, workspaceRoot, 1500*time.Millisecond, m.logger)
	if helper == nil {
		return nil
	}

	registry := lspresolver.NewResolverHelperRegistry()
	registry.Register(repoPrefix, helper)

	m.logger.Info("LSP-assisted resolution enabled via semmgr",
		zap.String("repo_prefix", repoPrefix),
		zap.String("workspace_root", workspaceRoot))

	return registry
}
