package semtypes

// Provider health states distinguish discovery from completed deep validation.
const (
	ProviderUnchecked   = "unchecked"
	ProviderReady       = "ready"
	ProviderUnavailable = "unavailable"
	ProviderFailed      = "error"
)

// ProviderStatus is the semantic service runtime status structure, used for monitoring/status query API responses.
type ProviderStatus struct {
	Name            string        `json:"name"`                       // Service name (LSP services have lsp- prefix).
	Language        string        `json:"language"`                   // Corresponding supported language.
	Status          string        `json:"status"`                     // One of the Provider health-state constants.
	HealthError     string        `json:"health_error,omitempty"`     // Error message when HealthCheck fails.
	CoveragePercent float64       `json:"coverage_percent,omitempty"` // Last semantic coverage percentage; omitted when no result.
	LastResult      *EnrichResult `json:"last_result,omitempty"`      // Last complete enrichment result object; omitted when no result.
}

// EnrichResult is the statistics result structure for a single semantic enrichment execution, serializable to JSON.
type EnrichResult struct {
	Provider         string         `json:"provider"`                    // Name of the service performing this enrichment.
	Language         string         `json:"language"`                    // Target language being processed.
	EdgesConfirmed   int            `json:"edges_confirmed"`             // High-confidence edges confirmed (marked EXTRACTED).
	EdgesRefuted     int            `json:"edges_refuted"`               // False-positive edges identified and deleted.
	EdgesAdded       int            `json:"edges_added"`                 // New code reference edges added in this scan.
	NodesEnriched    int            `json:"nodes_enriched"`              // Total nodes enriched with semantic metadata.
	SymbolsCovered   int            `json:"symbols_covered"`             // Number of symbols successfully resolved.
	SymbolsTotal     int            `json:"symbols_total"`               // Total symbols awaiting resolution in the file.
	CoveragePercent  float64        `json:"coverage_percent"`            // Symbol semantic coverage percentage.
	DurationMs       int64          `json:"duration_ms"`                 // Duration of this enrichment execution in milliseconds.
	SemanticUpgrades int            `json:"semantic_upgrades"`           // Semantic match upgrades (upgrades UNRS stub by name+file, not exact ID match).
	Diagnostics      []string       `json:"diagnostics,omitempty"`       // Non-fatal diagnostics reported by the semantic provider.
	DiagnosticCounts map[string]int `json:"diagnostic_counts,omitempty"` // Stable diagnostic codes and occurrence counts.
}
