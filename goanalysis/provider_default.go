package goanalysis

import (
	"os/exec"

	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// DefaultConfigs returns default configuration entries for the go/types compiler-level Go Provider.
// Callers can disable via enabled:false or switch between typecheck / callgraph modes via mode.
func DefaultConfigs() []semtypes.GoAnalysisProviderConfig {
	return []semtypes.GoAnalysisProviderConfig{
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "go-types", Priority: 1, Enabled: true}, Languages: []string{"go"}, Mode: "typecheck", HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:go\d+\.\d+\.\d+`}}}},
	}
}

// NewProviderFromConfig creates a go/types compiler-level Provider from a config entry.
// Returns nil if disabled or the go binary is unavailable.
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
