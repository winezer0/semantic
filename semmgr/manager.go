package semmgr

import (
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/lspresolver"
	"github.com/winezer0/semantic/scip"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes"
)

// Manager is responsible for coordinating multiple semantic services and orchestrating
// the semantic enrichment process.
type Manager struct {
	// providers is the list of all registered semantic service instances.
	providers []semtypes.Provider
	// config is the global configuration for the semantic enrichment layer.
	config semtypes.Config
	// logger is the logger instance.
	logger *slog.Logger
	// mu protects concurrent reads/writes to internal state.
	mu sync.RWMutex
	// lastResults caches the enrichment results from each service's last run.
	// key: service name, value: last enrichment result.
	lastResults map[string]*semtypes.EnrichResult
	// healthCache contains the latest completed deep probe for status reporting.
	// key: service name, value: nil means healthy, non-nil is the error.
	// Protected by mu; registration leaves health unchecked.
	healthCache      map[string]error
	probes           map[string]*healthProbe
	healthGeneration uint64
	probeWorkers     sync.WaitGroup
	closing          bool
}

// NewManager creates a semantic enrichment manager instance from the given config.
// Registration is explicit and never starts a deep probe.
func NewManager(cfg semtypes.Config, logger *slog.Logger) *Manager {
	m := &Manager{
		config:      cfg,
		logger:      logging.Normalize(logger),
		lastResults: make(map[string]*semtypes.EnrichResult),
		healthCache: make(map[string]error),
		probes:      make(map[string]*healthProbe),
	}
	return m
}

// RegisterProvider registers a semantic parsing service with the manager.
func (m *Manager) RegisterProvider(p semtypes.Provider) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers = append(m.providers, p)
	m.logger.Info("semantic provider registered", slog.String("name", p.Name()), slog.Any("languages", p.Languages()), slog.Bool("available", p.Available()))
}

// Config returns the current effective semantic enrichment config (read-only).
func (m *Manager) Config() semtypes.Config { return m.config }

// DisableLSP marks all LSP Providers as disabled at runtime,
// causing subsequent EnrichAll calls to skip LSP semantic services.
// Used for EnableLSP=false scenarios to prevent EnrichAll from accidentally spawning LSP subprocesses.
func (m *Manager) DisableLSP() {
	for i := range m.config.LSP {
		m.config.LSP[i].Enabled = false
	}
}

// providerDisabled reports whether the given service is explicitly configured as enabled: false.
// The supplemental service execution loop calls this for validation (supplemental services do not
// go through selectProviders' config filtering logic).
//
// Regular primary services go through selectProviders, which filters out Enabled=false services.
// Supplemental services bypass selectProviders, so this function is called separately before
// execution to check if the user has manually disabled the service.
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

// configPriorityFor gets the user-configured custom priority for a service (if any).
// The priority configured in .gortex.yaml overrides the LSP service's built-in default priority.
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

// selectProviders filters standard (non-supplemental) semantic services by language,
// selecting the highest-priority available provider for each language.
// Returns a map: language → best provider instance for that language.
func (m *Manager) selectProviders() map[string]semtypes.Provider {
	// Step 1: Collect all service configs into a map for quick access to enabled/priority.
	type configEntry struct {
		name     string // Service name.
		priority int    // User-configured priority.
		enabled  bool   // Whether the service is enabled in config.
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
	// Step 2: Group by language, storing each candidate service + its priority.
	type langCandidate struct {
		provider semtypes.Provider // Provider instance.
		priority int               // Effective priority value.
	}
	langCandidates := make(map[string][]langCandidate)
	for _, p := range m.providers {
		// Supplemental services are skipped — they don't participate in language priority competition.
		if semtypes.IsSupplemental(p) {
			continue
		}
		// Missing executables must not shadow an installed lower-priority candidate.
		// Health failures remain observable after selection; no deep probes run here.
		if !p.Available() {
			continue
		}
		// If the service is explicitly disabled in config, filter it out.
		ce, ok := configMap[p.Name()]
		if ok && !ce.enabled {
			continue
		}
		// Default fallback priority is 99 (higher number = lower priority).
		priority := 99
		if ok {
			priority = ce.priority
		}
		// Add the current service to the candidate list for each language it supports.
		for _, lang := range p.Languages() {
			langCandidates[lang] = append(langCandidates[lang], langCandidate{
				provider: p,
				priority: priority,
			})
		}
	}
	// Step 3: For each language, select the highest priority (lowest number) service.
	result := make(map[string]semtypes.Provider)
	for lang, candidates := range langCandidates {
		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].priority < candidates[j].priority
		})
		result[lang] = candidates[0].provider
	}
	return result
}

// Stats returns the current runtime status of all semantic services.
// Discovery and completed deep-probe states are reported separately.
func (m *Manager) Stats() []semtypes.ProviderStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var statuses []semtypes.ProviderStatus
	for _, p := range m.providers {
		for _, lang := range p.Languages() {
			status := semtypes.ProviderUnavailable
			var healthErrStr string
			if p.Available() {
				if err, ok := m.healthCache[p.Name()]; ok && err != nil {
					status = semtypes.ProviderFailed
					healthErrStr = err.Error()
				} else if ok {
					status = semtypes.ProviderReady
				} else {
					status = semtypes.ProviderUnchecked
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

// Close closes all semantic services.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closing = true
	m.mu.Unlock()
	m.probeWorkers.Wait()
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

// Enabled reports whether the global semantic enrichment switch is on.
func (m *Manager) Enabled() bool {
	return m.config.Enabled
}

// HasProviders reports discoverable candidates, including retryable failed probes.
func (m *Manager) HasProviders() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, p := range m.providers {
		if !p.Available() {
			continue
		}
		return true
	}
	return false
}

// AllProviders returns the raw, unfiltered list of all registered built-in services.
func (m *Manager) AllProviders() []semtypes.Provider {
	// Create an equal-length slice and copy to prevent external modification of m.providers.
	out := make([]semtypes.Provider, len(m.providers))
	copy(out, m.providers)
	return out
}

// ProviderForLanguage returns the highest-priority discoverable built-in service for the given
// language, or nil if no match is found. The returned service is the same one selectProviders
// selects and EnrichAll actually executes as the primary service.
func (m *Manager) ProviderForLanguage(lang string) semtypes.Provider {
	if !m.config.Enabled {
		return nil
	}
	candidates := m.selectProviders()
	return candidates[lang]
}

// DefaultConfig returns the semantic enrichment config merging defaults from all built-in
// Provider packages. Callers can override this config before passing it to NewManager + RegisterBuiltinProviders.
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

// RegisterBuiltinProviders registers all built-in semantic Providers based on the current Config.
//
// Driven by the unified NewProviderFromConfig pattern:
//
//	Layer 1 — tstypes     for _, tc := range cfg.TSTypes    { tstypes.NewProviderFromConfig(tc, logger) }
//	Layer 2 — goanalysis  for _, gc := range cfg.GoAnalysis { goanalysis.NewProviderFromConfig(gc, logger) }
//	Layer 3 — scip         for _, sc := range cfg.SCIP       { scip.NewProviderFromConfig(sc, timeout, logger) }
//	Layer 4 — lsp          Register LSP Provider directly, no longer through Router
//
// Typical usage:
//
//	mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)
//	mgr.RegisterBuiltinProviders()
func (m *Manager) RegisterBuiltinProviders() {
	logger := m.logger
	if logger == nil {
		logger = logging.Nop()
	}
	// Layer 1: In-process type resolver.
	for _, tc := range m.config.TSTypes {
		if p := tstypes.NewProviderFromConfig(&tc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}
	// Layer 2: go/types compiler-level Go Provider.
	for _, gc := range m.config.GoAnalysis {
		if p := goanalysis.NewProviderFromConfig(&gc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}
	// Layer 3: SCIP offline indexer.
	for _, sc := range m.config.SCIP {
		if p := scip.NewProviderFromConfig(&sc, m.config.TimeoutSeconds, logger); p != nil {
			m.RegisterProvider(p)
		}
	}
	// Layer 4: Register LSP Provider directly, no longer through Router.
	lspprovider.RefreshSpecIndexes(m.config.LSP)
	for _, lc := range m.config.LSP {
		if p := lspprovider.NewProviderFromConfig(&lc, logger); p != nil {
			m.RegisterProvider(p)
		}
	}
}

// GoAnalysisProvider returns the go/types compiler-level Go Provider instance.
// Iterates registered Providers and finds *goanalysis.Provider via type assertion.
func (m *Manager) GoAnalysisProvider() *goanalysis.Provider {
	for _, p := range m.providers {
		if gp, ok := p.(*goanalysis.Provider); ok {
			return gp
		}
	}
	return nil
}

// LSPProvider returns the first available LSP Provider instance.
func (m *Manager) LSPProvider() *lspprovider.Provider {
	for _, p := range m.providers {
		if lp, ok := p.(*lspprovider.Provider); ok && lp.Available() {
			return lp
		}
	}
	return nil
}

// BuildLSPHelper builds an LSPHelper instance for the resolver.
// Uses already-registered LSP Providers to avoid re-initialization.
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
		slog.String("repo_prefix", repoPrefix),
		slog.String("workspace_root", workspaceRoot))
	return registry
}
