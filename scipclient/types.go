package scipclient

import "github.com/winezer0/parser/basetypes"

// SCIPIndex is the in-memory structure for a parsed SCIP index.
type SCIPIndex struct {
	Documents       []SCIPDocument   `json:"documents"`        // Index data for all source files in the repository.
	ExternalSymbols []SCIPSymbolInfo `json:"external_symbols"` // External third-party dependency symbol information.
}

// SCIPDocument represents a single source file in a SCIP index.
type SCIPDocument struct {
	RelativePath string           `json:"relative_path"` // File path relative to the repository root.
	Occurrences  []SCIPOccurrence `json:"occurrences"`   // All symbol occurrence sites within this file.
	Symbols      []SCIPSymbolInfo `json:"symbols"`       // Metadata for symbols defined in this file.
}

// SCIP symbol role bitmask constants.
// Corresponds to the SymbolRoles field in the SCIP protocol, using bitwise OR for combinations.
const (
	SymbolRole_Definition     int32 = 1 << 0  // 0x01 - Symbol definition site.
	SymbolRole_Reference      int32 = 1 << 1  // 0x02 - Symbol reference site.
	SymbolRole_Implementation int32 = 1 << 2  // 0x04 - Interface/abstract method implementation site.
	SymbolRole_Declaration    int32 = 1 << 3  // 0x08 - Symbol declaration site (e.g. forward declaration).
	SymbolRole_Call           int32 = 1 << 4  // 0x10 - Function/method call site.
	SymbolRole_Type           int32 = 1 << 5  // 0x20 - Type reference site.
	SymbolRole_Parameter      int32 = 1 << 6  // 0x40 - Function parameter site.
	SymbolRole_Receiver       int32 = 1 << 7  // 0x80 - Method receiver site.
	SymbolRole_Literal        int32 = 1 << 8  // 0x100 - Literal reference site.
	SymbolRole_MacroExpansion int32 = 1 << 9  // 0x200 - Macro expansion site.
	SymbolRole_Attribute      int32 = 1 << 10 // 0x400 - Attribute/annotation site.
	SymbolRole_Documentation  int32 = 1 << 11 // 0x800 - Documentation reference site.
)

// SCIPOccurrence records a symbol occurrence (definition/reference/implementation, etc.) in a file.
type SCIPOccurrence struct {
	Range       []int32 `json:"range"`        // Symbol position range [startLine, startCol, endLine, endCol], 0-indexed.
	Symbol      string  `json:"symbol"`       // SCIP globally unique symbol identifier string.
	SymbolRoles int32   `json:"symbol_roles"` // Symbol role bitmask (definition, reference, implementation, etc.).
}

// IsDefinition reports whether this occurrence is a symbol definition.
// Uses bitwise AND with SymbolRole_Definition (value = 1).
func (o *SCIPOccurrence) IsDefinition() bool {
	return o.SymbolRoles&SymbolRole_Definition != 0
}

// IsReference reports whether this occurrence is a symbol reference.
func (o *SCIPOccurrence) IsReference() bool {
	return o.SymbolRoles&SymbolRole_Reference != 0
}

// IsImplementation reports whether this occurrence is an interface implementation.
func (o *SCIPOccurrence) IsImplementation() bool {
	return o.SymbolRoles&SymbolRole_Implementation != 0
}

// IsDeclaration reports whether this occurrence is a declaration.
func (o *SCIPOccurrence) IsDeclaration() bool {
	return o.SymbolRoles&SymbolRole_Declaration != 0
}

// IsCall reports whether this occurrence is a function call.
func (o *SCIPOccurrence) IsCall() bool {
	return o.SymbolRoles&SymbolRole_Call != 0
}

// IsType reports whether this occurrence is a type reference.
func (o *SCIPOccurrence) IsType() bool {
	return o.SymbolRoles&SymbolRole_Type != 0
}

// IsParameter reports whether this occurrence is a parameter.
func (o *SCIPOccurrence) IsParameter() bool {
	return o.SymbolRoles&SymbolRole_Parameter != 0
}

// IsReceiver reports whether this occurrence is a method receiver.
func (o *SCIPOccurrence) IsReceiver() bool {
	return o.SymbolRoles&SymbolRole_Receiver != 0
}

// IsLiteral reports whether this occurrence is a literal.
func (o *SCIPOccurrence) IsLiteral() bool {
	return o.SymbolRoles&SymbolRole_Literal != 0
}

// StartLine returns the starting line number, converted to the 1-based index
// commonly used by code editors. SCIP uses 0-based line numbers internally.
func (o *SCIPOccurrence) StartLine() int {
	if len(o.Range) >= 1 {
		return basetypes.SourceLineFromZeroBased(int(o.Range[0]))
	}
	return 0
}

// StartColumn returns the one-based project source column when SCIP supplied it.
func (o *SCIPOccurrence) StartColumn() (int, bool) {
	if len(o.Range) >= 2 {
		column := basetypes.SourceColumnFromZeroBased(int(o.Range[1]))
		return column, column > 0
	}
	return 0, false
}

// SCIPSymbolInfo holds the full metadata for a single symbol.
type SCIPSymbolInfo struct {
	Symbol        string             `json:"symbol"`        // Globally unique symbol identifier.
	Documentation []string           `json:"documentation"` // Multi-line doc comments.
	Relationships []SCIPRelationship `json:"relationships"` // Relationships to other symbols.
}

// SCIPRelationship describes a semantic relationship between two symbols.
type SCIPRelationship struct {
	Symbol           string `json:"symbol"`             // Target symbol identifier.
	IsImplementation bool   `json:"is_implementation"`  // Whether this is an interface implementation relationship.
	IsReference      bool   `json:"is_reference"`       // Whether this is a reference relationship.
	IsTypeDefinition bool   `json:"is_type_definition"` // Whether this is a type definition relationship.
}
