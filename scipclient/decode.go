package scipclient

import (
	"encoding/json"
	"fmt"
	"os"
)

const (
	expectedVarintWireTypeErrorFormat       = "expected wire type 0 (varint), got %d"
	invalidSCIPOccurrenceRangeWireTypeError = "invalid SCIP occurrence range wire type %d"
)

// protoReader is a minimal protobuf binary decoder.
// It implements only the Protobuf subset required by the SCIP protocol,
// avoiding a full protobuf third-party dependency.
type protoReader struct {
	data []byte // Binary data to parse.
	pos  int    // Current read offset.
}

// hasMore reports whether there are unread bytes remaining.
func (r *protoReader) hasMore() bool {
	return r.pos < len(r.data)
}

// readVarint reads a protobuf varint (uvarint).
func (r *protoReader) readVarint() (uint64, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("unexpected EOF")
	}
	var val uint64
	var shift uint
	for {
		if r.pos >= len(r.data) {
			return 0, fmt.Errorf("unexpected EOF")
		}
		b := r.data[r.pos]
		r.pos++
		val |= uint64(b&0x7F) << shift
		if b < 0x80 {
			break
		}
		shift += 7
		if shift >= 64 {
			return 0, fmt.Errorf("varint too long")
		}
	}
	return val, nil
}

func (r *protoReader) readVarintField(wireType int) (uint64, error) {
	if wireType != 0 {
		return 0, fmt.Errorf(expectedVarintWireTypeErrorFormat, wireType)
	}
	return r.readVarint()
}

// readTag reads a field tag, returning the field number and wire type.
func (r *protoReader) readTag() (fieldNum int, wireType int, err error) {
	v, err := r.readVarint()
	if err != nil {
		return 0, 0, err
	}
	fieldNum = int(v >> 3)
	wireType = int(v & 0x7)
	return fieldNum, wireType, nil
}

// readBytes reads a length-delimited (wire type 2) binary data block.
func (r *protoReader) readBytes(wireType int) ([]byte, error) {
	if wireType != 2 {
		return nil, fmt.Errorf("expected wire type 2 (length-delimited), got %d", wireType)
	}
	length, err := r.readVarint()
	if err != nil {
		return nil, err
	}
	if r.pos+int(length) > len(r.data) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	data := r.data[r.pos : r.pos+int(length)]
	r.pos += int(length)
	return data, nil
}

// readString reads a length-delimited field and returns it as a string.
func (r *protoReader) readString(wireType int) (string, error) {
	data, err := r.readBytes(wireType)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// skipField skips an entire field by its wire type, used to ignore uninteresting fields.
func (r *protoReader) skipField(wireType int) error {
	switch wireType {
	case 0: // varint
		_, err := r.readVarint()
		return err
	case 1: // 64-bit
		if r.pos+8 > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += 8
		return nil
	case 2: // length-delimited
		length, err := r.readVarint()
		if err != nil {
			return err
		}
		if r.pos+int(length) > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += int(length)
		return nil
	case 5: // 32-bit
		if r.pos+4 > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += 4
		return nil
	default:
		return fmt.Errorf("unknown wire type %d", wireType)
	}
}

// ParseSCIPFile reads and parses a SCIP index file.
// It supports two formats: JSON test format and standard Protobuf binary SCIP.
//
// The JSON serialization format is supported for simplified unit testing;
// production SCIP uses Protobuf binary.
// The production approach uses code generated from the official SCIP proto schema.
func ParseSCIPFile(path string) (*SCIPIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Try JSON first (compatible with test and dev scenarios).
	var index SCIPIndex
	if err := json.Unmarshal(data, &index); err == nil && len(index.Documents) > 0 {
		return &index, nil
	}
	// Fall back to protobuf binary decoding.
	idx, err := DecodeSCIPProtobuf(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse SCIP file (tried JSON and protobuf): %w", err)
	}
	return idx, nil
}

// DecodeSCIPProtobuf parses SCIP binary bytes into the internal SCIPIndex struct.
//
// SCIP Protobuf schema topology (only fields relevant to this implementation,
// following the latest SCIP protocol):
//
//	Top-level Index message: field 1 = Metadata, field 2 = Document[], field 3 = ExternalSymbol[]
//	Document message: field 1 = relative_path, field 2 = Occurrence[], field 3 = SymbolInformation[]
//	Occurrence message: field 1 = legacy range, fields 8/9 = typed range, field 2 = symbol, field 3 = symbol_roles
//	SymbolInformation message: field 1 = symbol, field 3 = documentation[], field 4 = Relationship[]
//	Relationship message: field 1 = symbol, field 2 = is_implementation, field 3 = is_reference, field 4 = is_type_definition
func DecodeSCIPProtobuf(data []byte) (*SCIPIndex, error) {
	index := &SCIPIndex{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		switch fieldNum {
		case 1: // Metadata
			metadataData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			metadata, err := decodeSCIPMetadata(metadataData)
			if err != nil {
				return nil, err
			}
			index.Metadata = metadata
		case 2: // Document
			docData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			doc, err := decodeSCIPDocument(docData)
			if err != nil {
				return nil, err
			}
			index.Documents = append(index.Documents, *doc)
		case 3: // ExternalSymbol
			symData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			sym, err := decodeSCIPSymbolInfo(symData)
			if err != nil {
				return nil, err
			}
			index.ExternalSymbols = append(index.ExternalSymbols, *sym)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}
	return index, nil
}

func decodeSCIPMetadata(data []byte) (*SCIPMetadata, error) {
	metadata := &SCIPMetadata{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		if fieldNum == 4 {
			value, err := reader.readVarintField(wireType)
			if err != nil {
				return nil, err
			}
			metadata.TextDocumentEncoding = SCIPTextEncoding(value)
			continue
		}
		if err := reader.skipField(wireType); err != nil {
			return nil, err
		}
	}
	return metadata, nil
}

// decodeSCIPDocument parses a single Document nested message from binary.
//
// SCIP Document protobuf schema:
//
//	field 1 = relative_path (string)
//	field 2 = occurrence[] (repeated message)
//	field 3 = symbol_information[] (repeated message)
//	field 4 = language (string) — NOT a path!
func decodeSCIPDocument(data []byte) (*SCIPDocument, error) {
	doc := &SCIPDocument{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		switch fieldNum {
		case 1: // relative_path (string) — note: newer SCIP versions use field 1
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			doc.RelativePath = s
		case 2: // occurrence (message)
			occData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			occ, err := decodeSCIPOccurrence(occData)
			if err != nil {
				return nil, err
			}
			doc.Occurrences = append(doc.Occurrences, *occ)
		case 3: // symbol (SymbolInformation message)
			symData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			sym, err := decodeSCIPSymbolInfo(symData)
			if err != nil {
				return nil, err
			}
			doc.Symbols = append(doc.Symbols, *sym)
		case 5: // optional UTF-8 source text
			text, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			doc.Text = text
			doc.textPresent = true
		case 6: // per-document position encoding
			encoding, err := reader.readVarintField(wireType)
			if err != nil {
				return nil, err
			}
			doc.PositionEncoding = SCIPPositionEncoding(encoding)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}
	return doc, nil
}

// decodeSCIPOccurrence parses a single Occurrence nested message from binary.
func decodeSCIPOccurrence(data []byte) (*SCIPOccurrence, error) {
	occ := &SCIPOccurrence{}
	var typedRange []int32
	typedRangeSet := false
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		switch fieldNum {
		case 1: // range (repeated int32, packed)
			if wireType == 2 { // length-delimited (packed encoding)
				rangeData, err := reader.readBytes(wireType)
				if err != nil {
					return nil, err
				}
				rr := &protoReader{data: rangeData}
				for rr.hasMore() {
					v, err := rr.readVarint()
					if err != nil {
						return nil, err
					}
					occ.Range = append(occ.Range, int32(v))
				}
			} else if wireType == 0 { // unpacked repeated int32
				v, err := reader.readVarintField(wireType)
				if err != nil {
					return nil, err
				}
				occ.Range = append(occ.Range, int32(v))
			} else {
				return nil, fmt.Errorf(invalidSCIPOccurrenceRangeWireTypeError, wireType)
			}
		case 2: // symbol (string)
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			occ.Symbol = s
		case 3: // symbol_roles (int32)
			v, err := reader.readVarintField(wireType)
			if err != nil {
				return nil, err
			}
			occ.SymbolRoles = int32(v)
		case 8: // single_line_range (typed form takes precedence)
			rangeData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			typedRange, err = decodeSCIPSingleLineRange(rangeData)
			if err != nil {
				return nil, err
			}
			typedRangeSet = true
		case 9: // multi_line_range (typed form takes precedence)
			rangeData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			typedRange, err = decodeSCIPMultiLineRange(rangeData)
			if err != nil {
				return nil, err
			}
			typedRangeSet = true
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}
	if typedRangeSet {
		occ.Range = typedRange
	}
	return occ, nil
}

func decodeSCIPSingleLineRange(data []byte) ([]int32, error) {
	line, startCharacter, endCharacter := int32(0), int32(0), int32(0)
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		if fieldNum >= 1 && fieldNum <= 3 {
			value, err := reader.readVarintField(wireType)
			if err != nil {
				return nil, err
			}
			switch fieldNum {
			case 1:
				line = int32(value)
			case 2:
				startCharacter = int32(value)
			case 3:
				endCharacter = int32(value)
			}
			continue
		}
		if err := reader.skipField(wireType); err != nil {
			return nil, err
		}
	}
	return []int32{line, startCharacter, line, endCharacter}, nil
}

func decodeSCIPMultiLineRange(data []byte) ([]int32, error) {
	values := [4]int32{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		if fieldNum >= 1 && fieldNum <= 4 {
			value, err := reader.readVarintField(wireType)
			if err != nil {
				return nil, err
			}
			values[fieldNum-1] = int32(value)
			continue
		}
		if err := reader.skipField(wireType); err != nil {
			return nil, err
		}
	}
	return values[:], nil
}

// decodeSCIPSymbolInfo parses a SymbolInformation nested message from binary.
func decodeSCIPSymbolInfo(data []byte) (*SCIPSymbolInfo, error) {
	sym := &SCIPSymbolInfo{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		switch fieldNum {
		case 1: // symbol (string)
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			sym.Symbol = s
		case 3: // documentation (repeated string)
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			sym.Documentation = append(sym.Documentation, s)
		case 4: // relationship (message)
			relData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			rel, err := decodeSCIPRelationship(relData)
			if err != nil {
				return nil, err
			}
			sym.Relationships = append(sym.Relationships, *rel)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}
	return sym, nil
}

// decodeSCIPRelationship parses a Relationship nested message from binary.
func decodeSCIPRelationship(data []byte) (*SCIPRelationship, error) {
	rel := &SCIPRelationship{}
	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}
		switch fieldNum {
		case 1: // symbol (string)
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			rel.Symbol = s
		case 2: // is_implementation (bool)
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsImplementation = v != 0
		case 3: // is_reference (bool)
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsReference = v != 0
		case 4: // is_type_definition (bool)
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsTypeDefinition = v != 0
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}
	return rel, nil
}

// ParseSCIPIndexFromReader parses SCIP index data from a byte slice.
// Unlike ParseSCIPFile (which takes a file path), this function is suitable
// for parsing from HTTP responses, pipes, and other sources.
func ParseSCIPIndexFromReader(data []byte) (*SCIPIndex, error) {
	var index SCIPIndex
	if err := json.Unmarshal(data, &index); err == nil && len(index.Documents) > 0 {
		return &index, nil
	}
	idx, err := DecodeSCIPProtobuf(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse SCIP data (tried JSON and protobuf): %w", err)
	}
	return idx, nil
}
