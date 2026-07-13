package goanalysis

import (
	"os/exec"

	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// DefaultConfigs 返回 go/types 编译器级 Go Provider 的默认配置条目。
// 调用方可通过 enabled:false 关闭，通过 mode 切换 typecheck / callgraph 模式。
func DefaultConfigs() []semtypes.GoAnalysisProviderConfig {
	return []semtypes.GoAnalysisProviderConfig{
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "go-types", Priority: 1, Enabled: true}, Languages: []string{"go"}, Mode: "typecheck", HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:go\d+\.\d+\.\d+`}}}},
	}
}

// NewProviderFromConfig 根据配置项创建 go/types 编译器级 Provider。
// 若配置 disabled 或 go 二进制不可用，返回 nil。
func NewProviderFromConfig(cfg *semtypes.GoAnalysisProviderConfig, logger *zap.Logger) *Provider {
	if !cfg.Enabled || cfg.Mode == "" {
		return nil
	}
	if _, err := exec.LookPath("go"); err != nil {
		return nil
	}
	var mode LoadMode
	switch cfg.Mode {
	case "callgraph":
		mode = ModeCallGraph
	default:
		mode = ModeTypeCheck
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	p := NewProvider(mode, false, logger)
	if len(cfg.HealthCheck) > 0 {
		p.healthCheck = make([]semtypes.HealthCheckSpec, len(cfg.HealthCheck))
		copy(p.healthCheck, cfg.HealthCheck)
	}
	return p
}
