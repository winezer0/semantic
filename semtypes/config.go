package semtypes

// Config stores configuration parameters for the semantic enrichment layer.
type Config struct {
	// Whether to enable semantic enrichment.
	Enabled bool `mapstructure:"enabled" yaml:"enabled"`
	// API call timeout in seconds.
	TimeoutSeconds int `mapstructure:"timeout_seconds" yaml:"timeout_seconds,omitempty"`
	// RefuteUnconfirmed whether to reject unconfirmed data (feature in development, not yet enabled).
	//RefuteUnconfirmed bool `mapstructure:"refute_unconfirmed" yaml:"refute_unconfirmed,omitempty"`
	// Process-level AST type resolver configuration list.
	TSTypes []TSTypesProviderConfig `mapstructure:"tstypes" yaml:"tstypes,omitempty"`
	// go/types compiler-level Go semantic provider configuration list.
	GoAnalysis []GoAnalysisProviderConfig `mapstructure:"goanalysis" yaml:"goanalysis,omitempty"`
	// SCIP offline batch indexer configuration list.
	SCIP []SCIPProviderConfig `mapstructure:"scip" yaml:"scip,omitempty"`
	// LSP language server configuration list.
	LSP []LSPProviderConfig `mapstructure:"lsp" yaml:"lsp,omitempty"`
}
