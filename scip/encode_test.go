package scip

import (
	"encoding/binary"

	"github.com/winezer0/semantic/scipclient"
)

// The following Protobuf encoding helper functions are used only in tests.

func encodeSCIPForTesting(index *scipclient.SCIPIndex) []byte {
	var buf []byte
	for _, doc := range index.Documents {
		docBytes := encodeSCIPDocumentForTesting(&doc)
		buf = appendTag(buf, 2, 2)
		buf = appendBytes(buf, docBytes)
	}
	return buf
}

func encodeSCIPDocumentForTesting(doc *scipclient.SCIPDocument) []byte {
	var buf []byte
	if doc.RelativePath != "" {
		buf = appendTag(buf, 1, 2) // SCIP Document field 1 = relative_path
		buf = appendBytes(buf, []byte(doc.RelativePath))
	}
	for _, occ := range doc.Occurrences {
		occBytes := encodeSCIPOccurrenceForTesting(&occ)
		buf = appendTag(buf, 2, 2)
		buf = appendBytes(buf, occBytes)
	}
	for _, sym := range doc.Symbols {
		symBytes := encodeSCIPSymbolInfoForTesting(&sym)
		buf = appendTag(buf, 3, 2)
		buf = appendBytes(buf, symBytes)
	}
	return buf
}

func encodeSCIPOccurrenceForTesting(occ *scipclient.SCIPOccurrence) []byte {
	var buf []byte
	if len(occ.Range) > 0 {
		var rangeBuf []byte
		for _, v := range occ.Range {
			rangeBuf = binary.AppendUvarint(rangeBuf, uint64(v))
		}
		buf = appendTag(buf, 1, 2)
		buf = appendBytes(buf, rangeBuf)
	}
	if occ.Symbol != "" {
		buf = appendTag(buf, 2, 2)
		buf = appendBytes(buf, []byte(occ.Symbol))
	}
	if occ.SymbolRoles != 0 {
		buf = appendTag(buf, 3, 0)
		buf = binary.AppendUvarint(buf, uint64(occ.SymbolRoles))
	}
	return buf
}

func encodeSCIPSymbolInfoForTesting(sym *scipclient.SCIPSymbolInfo) []byte {
	var buf []byte
	if sym.Symbol != "" {
		buf = appendTag(buf, 1, 2)
		buf = appendBytes(buf, []byte(sym.Symbol))
	}
	for _, doc := range sym.Documentation {
		buf = appendTag(buf, 3, 2)
		buf = appendBytes(buf, []byte(doc))
	}
	for _, rel := range sym.Relationships {
		relBytes := encodeSCIPRelationshipForTesting(&rel)
		buf = appendTag(buf, 4, 2)
		buf = appendBytes(buf, relBytes)
	}
	return buf
}

func encodeSCIPRelationshipForTesting(rel *scipclient.SCIPRelationship) []byte {
	var buf []byte
	if rel.Symbol != "" {
		buf = appendTag(buf, 1, 2)
		buf = appendBytes(buf, []byte(rel.Symbol))
	}
	if rel.IsImplementation {
		buf = appendTag(buf, 2, 0)
		buf = binary.AppendUvarint(buf, 1)
	}
	return buf
}

func appendTag(buf []byte, fieldNum, wireType int) []byte {
	return binary.AppendUvarint(buf, uint64(fieldNum<<3|wireType))
}

func appendBytes(buf, data []byte) []byte {
	buf = binary.AppendUvarint(buf, uint64(len(data)))
	return append(buf, data...)
}
