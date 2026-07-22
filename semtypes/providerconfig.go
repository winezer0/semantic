package semtypes

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ProviderConfigEntry is the common base field for all semantic Provider config entries.
// TSTypesProviderConfig / SCIPProviderConfig / LSPProviderConfig all embed this structure
// to inherit the three common properties Name / Enabled / Priority, avoiding field duplication.
type ProviderConfigEntry struct {
	// Service name.
	Name string `mapstructure:"name" yaml:"name"`
	// Whether the service provider is enabled.
	Enabled bool `mapstructure:"enabled" yaml:"enabled"`
	// Service priority; lower values indicate higher priority.
	Priority int `mapstructure:"priority" yaml:"priority,omitempty"`
}

// TSTypesProviderConfig is the configuration item for the in-process AST type resolver (tstypes).
// Runs entirely in-process with no external binary dependencies. Can be used to disable or adjust parsing priority for specific languages.
type TSTypesProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
}

// GoAnalysisProviderConfig is the configuration item for the go/types compiler-level Go semantic Provider.
// Based on go/packages + go/types real compilation to load Go code, with accuracy far exceeding AST.
// Mode options: typecheck (type checking, ~5-10s), callgraph (including SSA+VTA call graph, ~15-30s).
// Only activated when the go binary is available in PATH.
type GoAnalysisProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
	// Mode: typecheck (default) or callgraph.
	Mode string `mapstructure:"mode" yaml:"mode,omitempty"`
	// HealthCheck health check detection items list. Empty uses default three-level cascade probe (--version → version → short-lived startup).
	// Example: []{Args: "version", ExpectOutput: "go"} means executing `go version` and checking output contains "go".
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
}

// SCIPProviderConfig is the configuration item for the SCIP offline batch indexer.
// Executes offline semantic indexing by launching external scip-* binaries (scip-go / scip-typescript / scip-python etc.).
type SCIPProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Command             string   `mapstructure:"command" yaml:"command"`
	Args                []string `mapstructure:"args" yaml:"args,omitempty"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
	// HealthCheck health check detection items list. Empty uses default three-level cascade probe.
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
}

// LSPProviderConfig describes the startup configuration, supported languages, and route-matching file extensions for a single LSP language server.
// It executes online semantic queries by launching external LSP binaries (gopls / tsserver / rust-analyzer etc.).
// This structure is the only trusted data source for config registration and runtime routing:
// 1. Used by gortex daemon / gortex mcp / gortex server to load default built-in service configurations
// 2. The runtime routing module creates request handler Providers for corresponding languages on first access based on file extensions
type LSPProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	// Command is the executable name for the daemon to launch, e.g. rust-analyzer, typescript-language-server, pyright-langserver.
	Command string `mapstructure:"command" yaml:"command,omitempty"`
	// Args are the post-launch arguments; most language servers use standard stdio communication and need --stdio type args here.
	Args []string `mapstructure:"args" yaml:"args,omitempty"`
	// Languages is the set of internal language codes this service can handle; the manager uses this field for multi-language priority routing.
	Languages []string `mapstructure:"languages" yaml:"languages"`
	// Daemon marks whether the LSP service should be kept resident across multiple semantic enrichment sessions.
	// All current language servers benefit from being persistent; this field is reserved for future fine-tuning.
	Daemon bool `mapstructure:"daemon" yaml:"daemon,omitempty"`
	// MaxParallel is the upper limit of concurrent LSP requests allowed for this service; 10 is a safe baseline.
	// gopls and rust-analyzer can both stably handle 10 parallel requests without backpressure blocking.
	MaxParallel int `mapstructure:"max_parallel" yaml:"max_parallel,omitempty"`
	// Env appends environment variables for this LSP subprocess, format KEY=VALUE, added to the daemon's own environment.
	// Default configurations are all empty; only populated when users customize services in .gortex.yaml (e.g. specifying JAVA_HOME for jdtls).
	Env []string `mapstructure:"env" yaml:"env,omitempty"`
	// Connect when non-empty switches to passive connection mode, no longer launching local subprocess via Command+Args.
	// Gortex actively connects to the specified network endpoint, sending/receiving JSON-RPC messages over TCP/Unix sockets.
	// Design purpose: share an already-running LSP service with the IDE, avoiding creating 200~500MB independent subprocesses per language.
	Connect *ConnectConfig `mapstructure:"connect" yaml:"connect,omitempty"`
	// HealthCheck health check detection items list. Empty uses default three-level cascade probe.
	// Example: []{Args: "version", ExpectOutput: "gopls"}
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
	// DependsOn lists other binaries this LSP depends on and their verification parameters.
	// HealthCheck will execute exec.Command(dep, args...) for each, all must exit 0 before proceeding.
	DependsOn []CMDHealthCheckSpec `mapstructure:"depends_on" yaml:"depends_on,omitempty"`
	// Preflights declares the list of pre-check task names needed before this Provider starts.
	// Executed sequentially in list order.
	Preflights []string `mapstructure:"preflights" yaml:"preflights,omitempty"`
	// Extensions are file suffixes (with leading dot) that trigger routing to this service; runtime routing depends on this field for file distribution.
	Extensions []string
	// LanguageIDs maps file extensions to LSP standard languageId, used for didOpen messages; when no matching extension, falls back to the first value in Languages array.
	LanguageIDs map[string]string
	// AlternativeCommands is a list of alternative executables tried when the main Command is not found in PATH; the first one found is used.
	// Adapts to multiple installation channels, e.g. npm global install of tsserver vs typescript-language-server.
	AlternativeCommands []ServerAlt
	// InitializationOptions are service-specific configuration parameters carried in the LSP initialize request.
	// jdtls configures Maven/Gradle project import rules here, allowing the service to fully resolve dependencies and avoid blank project mode loading only JRE.
	// gopls, rust-analyzer etc. without special requirements can set this to nil.
	InitializationOptions json.RawMessage `json:"initializationOptions,omitempty"`
	// InitDelay is the forced wait time (in seconds) after sending the initialized notification.
	// Used for older or simple LSP servers that don't send progress notifications but need time to initialize. Default is 0.
	InitDelay int `mapstructure:"init_delay" yaml:"init_delay,omitempty"`
	// InitTimeout is the maximum timeout (in seconds) to wait for the LSP server to report background task completion via $/progress.
	// If 0, does not wait for progress notifications. For services requiring long indexing (e.g. rust-analyzer), recommend setting to 30 or higher.
	InitTimeout int `mapstructure:"init_timeout" yaml:"init_timeout,omitempty"`
}

// ConnectConfig LSP passive connection configuration.
// Stored here rather than in the lsp package to avoid circular import dependencies (lsp package depends on Provider/EnrichResult types in lsptypes).
type ConnectConfig struct {
	// Network type for communication, values: tcp / unix.
	Network string `mapstructure:"network" yaml:"network"`
	// Server address, tcp format e.g. 127.0.0.1:8080, unix is local socket file path.
	Address string `mapstructure:"address" yaml:"address"`
	// Whether to fall back to local subprocess launch on connection failure.
	FallbackSpawn bool `mapstructure:"fallback_spawn" yaml:"fallback_spawn,omitempty"`
}

// ServerAlt alternative launch command configuration for a language server.
type ServerAlt struct {
	Command string   // Alternative executable name.
	Args    []string // Alternative argument list.
}

// Validate checks the validity of ConnectSpec configuration, returns obvious configuration errors.
// Returns nil for valid configuration; returns field missing/format error description for invalid configuration.
// A nil receiver means passive connection is not enabled, no error, direct use of local process launch mode.
func (c *ConnectConfig) Validate() error {
	if c == nil {
		return nil
	}
	if strings.TrimSpace(c.Network) == "" && strings.TrimSpace(c.Address) == "" {
		return fmt.Errorf("lsp.connect: network and address are required")
	}
	if strings.TrimSpace(c.Network) == "" {
		return fmt.Errorf("lsp.connect: network is required (tcp or unix)")
	}
	if strings.TrimSpace(c.Address) == "" {
		return fmt.Errorf("lsp.connect: address is required")
	}
	switch strings.ToLower(strings.TrimSpace(c.Network)) {
	case "tcp", "tcp4", "tcp6", "unix":
	default:
		return fmt.Errorf("lsp.connect: unsupported network %q (want tcp or unix)", c.Network)
	}
	return nil
}
