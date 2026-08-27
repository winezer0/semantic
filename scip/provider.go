package scip

import (
	"fmt"
	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/semtypes"
	"log/slog"
	"os/exec"
	"time"
)

// Provider runs SCIP indexing tools and imports the generated index data into the global code relationship graph.
type Provider struct {
	command   string        // SCIP indexer executable name.
	args      []string      // Additional args to pass to the indexer on startup.
	languages []string      // Language identifiers this provider supports.
	timeout   time.Duration // Index execution timeout duration.
	logger    *slog.Logger  // Logger instance.
	// healthCheck lists health check items. When empty, uses the default three-level cascade probe.
	healthCheck []semtypes.HealthCheckSpec
	// definitionsOnly enables fast-path processing: only imports symbol definition records
	// (symbol map + code coverage data), skipping the expensive reference-edge building phase.
	// Used for C#/.NET coverage scenarios where only compiler-level symbol coverage stats are
	// needed, without full reference resolution capability.
	definitionsOnly bool
}

// NewProvider creates a SCIP index provider with the given command, args, and supported languages.
// timeoutSec: index execution timeout in seconds; if <= 0, defaults to 120 seconds.
func NewProvider(command string, args []string, languages []string, timeoutSec int, logger *slog.Logger) *Provider {
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	return &Provider{
		command:   command,
		args:      args,
		languages: languages,
		timeout:   time.Duration(timeoutSec) * time.Second,
		logger:    logging.Normalize(logger),
	}
}

// WithDefinitionsOnly enables definitions-only fast mode using a builder-chain style.
// When enabled, only symbol definitions are processed, skipping all reference edge resolution, significantly reducing indexing time.
func (p *Provider) WithDefinitionsOnly() *Provider {
	p.definitionsOnly = true
	return p
}

// Name returns the SCIP provider identifier, formatted as scip-<first language>.
func (p *Provider) Name() string { return "scip-" + p.languages[0] }

// Languages returns all language identifiers this provider supports.
func (p *Provider) Languages() []string { return p.languages }

// Close releases resources; SCIP provider has no persistent resources, returns nil directly.
func (p *Provider) Close() error { return nil }

// Available checks whether the SCIP indexer executable exists in the local environment.
func (p *Provider) Available() bool {
	_, err := exec.LookPath(p.command)
	return err == nil
}

// HealthCheck runs the SCIP indexer --version to verify the runtime environment (e.g., scip-typescript depends on Node).
// absRoot is ignored (SCIP does not need project context file validation).
func (p *Provider) HealthCheck(absRoot string) error {
	if _, err := exec.LookPath(p.command); err != nil {
		return fmt.Errorf("scip indexer %q not found: %w", p.command, err)
	}
	return health.Check(p.command, p.healthCheck, "")
}
