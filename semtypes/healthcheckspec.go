package semtypes

import "encoding/json"

// CMDHealthCheckSpec defines configuration for command-line output based probing.
// When Args is empty, only checks exit 0 without inspecting output content.
//
// Matching pattern supports prefix syntax:
//
//	"regex:<expr>"  regex matching, e.g. "regex:gopls v\d+\.\d+"
//	"string:<sub>"  substring matching (explicit declaration)
//	"<sub>"         default substring matching (backward compatible)
type CMDHealthCheckSpec struct {
	Command          string   `mapstructure:"command" yaml:"command,omitempty"`                     // Optional: command to check, empty uses Provider's main command.
	Args             []string `mapstructure:"args" yaml:"args"`                                     // Arguments to pass to the binary, e.g. []string{"--version"}.
	ExpectOutput     string   `mapstructure:"expect_output" yaml:"expect_output,omitempty"`         // Expected output matching pattern (allowlist, supports regex:/string: prefix).
	UnexpectedOutput string   `mapstructure:"unexpected_output" yaml:"unexpected_output,omitempty"` // Forbidden output matching pattern (blocklist, supports regex:/string: prefix).
}

// HealthCheckStrategy represents the execution strategy for health checks.
type HealthCheckStrategy string

const (
	HealthCheckCMD HealthCheckStrategy = "cmd"
	HealthCheckLSP HealthCheckStrategy = "lsp"
)

// LSPHealthCheckSpec represents additional parameters for health checks executed via the LSP protocol.
type LSPHealthCheckSpec struct {
	WorkspaceRoot         string          `mapstructure:"workspace_root" yaml:"workspace_root,omitempty"`
	InitializationOptions json.RawMessage `mapstructure:"initialization_options" yaml:"initialization_options,omitempty"`
	// ProjectConfigFiles declares the list of project config file patterns (filepath.Glob format) required for this LSP to function.
	// Health check will verify that at least one of these files exists in the workspace.
	// Empty means this LSP does not require specific project files (e.g. pyright can work with single files).
	ProjectConfigFiles []string `mapstructure:"project_config_files" yaml:"project_config_files,omitempty"`
}

// HealthCheckSpec defines the generic configuration and strategy branching for health checks.
// Strategy determines which detection strategy to use, with corresponding configuration parameters in the CMD or LSP branch.
type HealthCheckSpec struct {
	OS       []string            `mapstructure:"os" yaml:"os,omitempty"`             // List of supported operating systems (e.g. "windows", "linux", "darwin"); empty means all systems supported.
	Strategy HealthCheckStrategy `mapstructure:"strategy" yaml:"strategy,omitempty"` // Health check strategy; empty or command means command output probing, lsp means LSP handshake probing.

	// Strategy branches: depending on the Strategy value, only one of these fields takes effect.
	CMD *CMDHealthCheckSpec `mapstructure:"cmd" yaml:"cmd,omitempty"` // Command strategy additional parameters; takes effect when strategy is empty or command.
	LSP *LSPHealthCheckSpec `mapstructure:"lsp" yaml:"lsp,omitempty"` // LSP strategy additional parameters; takes effect when strategy is lsp.
}

// GetCMDArgs extracts command line arguments from HealthCheckSpec.
func (s *HealthCheckSpec) GetCMDArgs() []string {
	if s.CMD != nil {
		return s.CMD.Args
	}
	return nil
}

// GetCMDSpecs extracts Command strategy parameters from HealthCheckSpec.
func (s *HealthCheckSpec) GetCMDSpecs() ([]string, string, string) {
	if s.CMD != nil {
		return s.CMD.Args, s.CMD.ExpectOutput, s.CMD.UnexpectedOutput
	}
	return nil, "", ""
}
