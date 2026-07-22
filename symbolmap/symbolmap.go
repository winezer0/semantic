package symbolmap

// SymbolMap is a bidirectional mapping container: external symbol ID ↔ Gortex internal node ID.
// External IDs come from SCIP URIs, Go type system object IDs, LSP symbol URIs, etc.
// It bridges the symbol ID systems of third-party semantic tools (LSP/SCIP) and the internal graph database.
type SymbolMap struct {
	// externalToGortex maps external symbol ID → Gortex internal node ID.
	externalToGortex map[string]string
	// gortexToExternal maps Gortex internal node ID → external symbol ID (reverse index).
	gortexToExternal map[string]string
}

// NewSymbolMap creates an empty bidirectional symbol mapping table.
func NewSymbolMap() *SymbolMap {
	return &SymbolMap{
		externalToGortex: make(map[string]string),
		gortexToExternal: make(map[string]string),
	}
}

// Add registers a bidirectional mapping: external symbol ID <=> Gortex node ID.
func (m *SymbolMap) Add(externalID, gortexID string) {
	m.externalToGortex[externalID] = gortexID
	m.gortexToExternal[gortexID] = externalID
}

// GortexID looks up the Gortex internal node ID by external symbol ID.
// Returns (nodeID, exists).
func (m *SymbolMap) GortexID(externalID string) (string, bool) {
	id, ok := m.externalToGortex[externalID]
	return id, ok
}

// ExternalID looks up the external symbol ID bound to a Gortex internal node ID.
// Returns (externalID, exists).
func (m *SymbolMap) ExternalID(gortexID string) (string, bool) {
	id, ok := m.gortexToExternal[gortexID]
	return id, ok
}

// Size returns the total number of registered symbol mappings.
func (m *SymbolMap) Size() int {
	return len(m.externalToGortex)
}
