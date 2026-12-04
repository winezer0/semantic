package scipclient

import "github.com/winezer0/parser/basetypes"

// SCIPIndex is the in-memory structure for a parsed SCIP index.
type SCIPIndex struct {
	Metadata        *SCIPMetadata    `json:"metadata,omitempty"` // Index-wide source-file encoding metadata.
	Documents       []SCIPDocument   `json:"documents"`          // Index data for all source files in the repository.
	ExternalSymbols []SCIPSymbolInfo `json:"external_symbols"`   // External third-party dependency symbol information.
}

// SCIPTextEncoding describes source files on disk, not the units used by occurrence ranges.
type SCIPTextEncoding int32

const (
	SCIPTextEncodingUnspecified SCIPTextEncoding = 0
	SCIPTextEncodingUTF8        SCIPTextEncoding = 1
	SCIPTextEncodingUTF16       SCIPTextEncoding = 2
)

// SCIPMetadata contains Index-level file metadata.
type SCIPMetadata struct {
	TextDocumentEncoding SCIPTextEncoding `json:"text_document_encoding,omitempty"`
}

// SCIPPositionEncoding describes the character unit used in one Document's ranges.
type SCIPPositionEncoding int32

const (
	SCIPPositionEncodingUnspecified SCIPPositionEncoding = 0
	SCIPPositionEncodingUTF8        SCIPPositionEncoding = 1
	SCIPPositionEncodingUTF16       SCIPPositionEncoding = 2
	SCIPPositionEncodingUTF32       SCIPPositionEncoding = 3
)

// SCIPDocument represents a single source file in a SCIP index.
type SCIPDocument struct {
	RelativePath     string               `json:"relative_path"`  // File path relative to the repository root.
	Occurrences      []SCIPOccurrence     `json:"occurrences"`    // All symbol occurrence sites within this file.
	Symbols          []SCIPSymbolInfo     `json:"symbols"`        // Metadata for symbols defined in this file.
	Text             string               `json:"text,omitempty"` // Optional UTF-8 source snapshot from the index.
	PositionEncoding SCIPPositionEncoding `json:"position_encoding,omitempty"`
	textPresent      bool
}

// HasText reports whether the index supplied the document's UTF-8 text snapshot.
func (d *SCIPDocument) HasText() bool {
	return d != nil && (d.textPresent || d.Text != "")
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

// RangePositions returns the raw zero-based half-open range, accepting legacy three- and four-value forms.
func (o *SCIPOccurrence) RangePositions() (startLine, startCharacter, endLine, endCharacter int, ok bool) {
	if o == nil {
		return 0, 0, 0, 0, false
	}
	switch len(o.Range) {
	case 3:
		startLine, startCharacter, endCharacter = int(o.Range[0]), int(o.Range[1]), int(o.Range[2])
		endLine = startLine
	case 4:
		startLine, startCharacter, endLine, endCharacter = int(o.Range[0]), int(o.Range[1]), int(o.Range[2]), int(o.Range[3])
	default:
		return 0, 0, 0, 0, false
	}
	if startLine < 0 || startCharacter < 0 || endLine < 0 || endCharacter < 0 {
		return 0, 0, 0, 0, false
	}
	// Preserve the half-open range contract even when no source snapshot is available for bounds checks.
	if endLine < startLine || (endLine == startLine && endCharacter < startCharacter) {
		return 0, 0, 0, 0, false
	}
	return startLine, startCharacter, endLine, endCharacter, true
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

// StartCharacter returns the raw zero-based start character in the Document's range encoding.
func (o *SCIPOccurrence) StartCharacter() (int, bool) {
	if len(o.Range) >= 2 {
		character := int(o.Range[1])
		return character, character >= 0
	}
	return 0, false
}

// StartColumn returns a one-based legacy range offset, not a public UTF-8 byte column.
//
// Deprecated: SCIP range units depend on Document.PositionEncoding and cannot be
// converted to a public byte column without the matching source snapshot. Use
// RangePositions and convert the full range at the SCIP adapter boundary.
func (o *SCIPOccurrence) StartColumn() (int, bool) {
	character, ok := o.StartCharacter()
	if !ok {
		return 0, false
	}
	return character + basetypes.SourceColumnBase, true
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
