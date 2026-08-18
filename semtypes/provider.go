package semtypes

import (
	"context"

	"github.com/winezer0/parser/memstore"
)

// Provider is the standard interface for semantic parsing services.
// Used by various language analysis backends (SCIP, go/types, LSP services, etc.)
// to supplement graph database nodes and edges with high-precision semantic information.
type Provider interface {
	// Name returns a human-readable service identifier, e.g. "scip-go", "go-typecheck", "gopls".
	Name() string

	// Languages returns the list of language codes supported by this service, e.g. ["go"].
	Languages() []string

	// Available checks whether the service can run normally.
	// Checks external dependencies: whether the corresponding binary exists in PATH, go environment readiness, etc.
	Available() bool

	// HealthCheck performs in-depth availability detection: actually attempts to start/verify the Provider's runtime environment.
	// Unlike Available() which only checks if the binary is in PATH, HealthCheck
	// actually attempts to start/verify the Provider's runtime environment (such as Java version, Go toolchain version, indexer trial run, etc.).
	// Constraint: HealthCheck must return within 5 seconds, otherwise it's considered unavailable. Implementations should manage their own timeout.
	// absRoot is the project root path; LSP Provider uses it for project config file validation (e.g. whether Cargo.toml/.csproj exists);
	// non-LSP Providers can ignore this parameter.
	HealthCheck(absRoot string) error

	// Enrich performs a full semantic enrichment for the specified repository root.
	// Functions: upgrade edge confidence, supplement missing reference relationships, fill node metadata Meta.
	// Execution timing: after tree-sitter syntax tree indexing and basic parsing are complete.
	Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*EnrichResult, error)

	// EnrichFile performs incremental semantic enrichment for a single changed file and its direct dependencies.
	// Triggered by file watch mode for incremental updates; returns nil if the service does not support incremental parsing.
	EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot string, filePath string) (*EnrichResult, error)

	// Close releases all resources held by the service: background daemon processes, temp files, network connections, etc.
	Close() error
}
