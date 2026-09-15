package goanalysis

import (
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/semtypes"
	"log/slog"
	"os/exec"
)

// DefaultConfigs returns default configuration entries for the go/types compiler-level Go Provider.
// Callers can disable the provider via enabled:false.
func DefaultConfigs() []semtypes.GoAnalysisProviderConfig {
	return []semtypes.GoAnalysisProviderConfig{
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "go-typecheck", Priority: 1, Enabled: true}, Languages: []string{"go"}, HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:go\d+\.\d+\.\d+`}}}},
	}
}

// NewProviderFromConfig creates a typecheck-only go/types Provider from a config entry.
// Returns nil if disabled, unsupported, or the go binary is unavailable.
func NewProviderFromConfig(cfg *semtypes.GoAnalysisProviderConfig, logger *slog.Logger) *Provider {
	if !cfg.Enabled {
		return nil
	}
	if _, err := exec.LookPath("go"); err != nil {
		return nil
	}
	if logger == nil {
		logger = logging.Nop()
	}
	p := NewProvider(cfg.IncludeTests, logger)
	if len(cfg.HealthCheck) > 0 {
		p.healthCheck = make([]semtypes.HealthCheckSpec, len(cfg.HealthCheck))
		copy(p.healthCheck, cfg.HealthCheck)
	}
	return p
}
