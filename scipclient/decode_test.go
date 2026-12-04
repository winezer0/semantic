package scipclient

import (
	"reflect"
	"testing"
)

func appendProtoVarint(dst []byte, value uint64) []byte {
	for value >= 0x80 {
		dst = append(dst, byte(value)|0x80)
		value >>= 7
	}
	return append(dst, byte(value))
}

func appendProtoVarintField(dst []byte, field int, value uint64) []byte {
	dst = appendProtoVarint(dst, uint64(field<<3))
	return appendProtoVarint(dst, value)
}

func appendProtoBytesField(dst []byte, field int, value []byte) []byte {
	dst = appendProtoVarint(dst, uint64(field<<3|2))
	dst = appendProtoVarint(dst, uint64(len(value)))
	return append(dst, value...)
}

func TestDecodeSCIPProtobufRetainsRangeAndSourceEncodings(t *testing.T) {
	metadata := appendProtoVarintField(nil, 3, 1) // Unknown metadata fields must remain skippable.
	metadata = appendProtoVarintField(metadata, 4, uint64(SCIPTextEncodingUTF16))
	document := appendProtoBytesField(nil, 1, []byte("main.go"))
	document = appendProtoBytesField(document, 4, []byte("go")) // Language is unrelated to path and position encoding.
	document = appendProtoBytesField(document, 3, appendProtoBytesField(nil, 1, []byte("main.Target")))
	document = appendProtoBytesField(document, 5, []byte("你好 target\n"))
	document = appendProtoVarintField(document, 6, uint64(SCIPPositionEncodingUTF16))

	legacyOccurrence := appendProtoBytesField(nil, 1, []byte{1, 2, 1, 5})
	legacyOccurrence = appendProtoBytesField(legacyOccurrence, 2, []byte("legacy"))
	legacyOccurrence = appendProtoVarintField(legacyOccurrence, 3, uint64(SymbolRole_Reference))

	singleLineRange := appendProtoVarintField(nil, 1, 1)
	singleLineRange = appendProtoVarintField(singleLineRange, 2, 3)
	singleLineRange = appendProtoVarintField(singleLineRange, 3, 9)
	singleLineRange = appendProtoVarintField(singleLineRange, 7, 1)
	typedOccurrence := appendProtoBytesField(nil, 1, []byte{1, 2, 1, 5})
	typedOccurrence = appendProtoBytesField(typedOccurrence, 8, singleLineRange)
	typedOccurrence = appendProtoBytesField(typedOccurrence, 2, []byte("typed"))

	multiLineRange := appendProtoVarintField(nil, 1, 1)
	multiLineRange = appendProtoVarintField(multiLineRange, 2, 3)
	multiLineRange = appendProtoVarintField(multiLineRange, 3, 2)
	multiLineRange = appendProtoVarintField(multiLineRange, 4, 4)
	multiLineRange = appendProtoVarintField(multiLineRange, 8, 1)
	multiLineOccurrence := appendProtoBytesField(nil, 9, multiLineRange)
	multiLineOccurrence = appendProtoBytesField(multiLineOccurrence, 2, []byte("multiline"))

	document = appendProtoBytesField(document, 2, legacyOccurrence)
	document = appendProtoBytesField(document, 2, typedOccurrence)
	document = appendProtoBytesField(document, 2, multiLineOccurrence)
	indexBytes := appendProtoBytesField(nil, 1, metadata)
	indexBytes = appendProtoBytesField(indexBytes, 2, document)

	index, err := DecodeSCIPProtobuf(indexBytes)
	if err != nil {
		t.Fatalf("DecodeSCIPProtobuf() error = %v", err)
	}
	if index.Metadata == nil || index.Metadata.TextDocumentEncoding != SCIPTextEncodingUTF16 {
		t.Fatalf("metadata = %#v, want UTF-16 disk encoding", index.Metadata)
	}
	if len(index.Documents) != 1 {
		t.Fatalf("documents = %#v, want one", index.Documents)
	}
	doc := index.Documents[0]
	if doc.PositionEncoding != SCIPPositionEncodingUTF16 || !doc.HasText() || doc.Text != "你好 target\n" {
		t.Fatalf("document source metadata = %#v, want UTF-16 ranges and supplied text", doc)
	}
	if len(doc.Symbols) != 1 || doc.Symbols[0].Symbol != "main.Target" {
		t.Fatalf("document symbols = %#v, want the decoded symbol information", doc.Symbols)
	}
	wantRanges := [][]int32{{1, 2, 1, 5}, {1, 3, 1, 9}, {1, 3, 2, 4}}
	for index, want := range wantRanges {
		if !reflect.DeepEqual(doc.Occurrences[index].Range, want) {
			t.Errorf("occurrence %d range = %v, want %v", index, doc.Occurrences[index].Range, want)
		}
	}
	if _, _, _, _, ok := doc.Occurrences[0].RangePositions(); !ok {
		t.Fatal("legacy range did not retain its four-value range")
	}
}

func TestDecodeSCIPDocumentRejectsMalformedPositionAndNestedFields(t *testing.T) {
	malformedOccurrence := appendProtoVarint(nil, 1<<3|1)
	malformedSymbol := appendProtoVarintField(nil, 1, 1)
	malformedUnknownLength := appendProtoVarint(nil, 4<<3|2)
	malformedUnknownLength = appendProtoVarint(malformedUnknownLength, 4)
	tests := []struct {
		name string
		data []byte
	}{
		{name: "truncated tag", data: []byte{0x80}},
		{name: "relative path has wrong wire type", data: appendProtoVarintField(nil, 1, 1)},
		{name: "occurrence has wrong wire type", data: appendProtoVarintField(nil, 2, 1)},
		{name: "occurrence payload is malformed", data: appendProtoBytesField(nil, 2, malformedOccurrence)},
		{name: "symbol payload is malformed", data: appendProtoBytesField(nil, 3, malformedSymbol)},
		{name: "source text has wrong wire type", data: appendProtoVarintField(nil, 5, 1)},
		{name: "range encoding has wrong wire type", data: appendProtoBytesField(nil, 6, []byte{1})},
		{name: "unknown field is truncated", data: malformedUnknownLength},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeSCIPDocument(test.data); err == nil {
				t.Fatal("decodeSCIPDocument() succeeded for malformed document")
			}
		})
	}
}

func TestSCIPOccurrenceRangePositionsAcceptsThreeValueLegacyRange(t *testing.T) {
	occurrence := SCIPOccurrence{Range: []int32{4, 7, 10}}
	startLine, startCharacter, endLine, endCharacter, ok := occurrence.RangePositions()
	if !ok || startLine != 4 || startCharacter != 7 || endLine != 4 || endCharacter != 10 {
		t.Fatalf("RangePositions() = %d,%d,%d,%d,%t", startLine, startCharacter, endLine, endCharacter, ok)
	}
}

func TestDecodeSCIPProtobufRejectsMalformedPositionFields(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{
			name: "metadata text encoding has wrong wire type",
			data: appendProtoBytesField(nil, 1, appendProtoBytesField(nil, 4, []byte{1})),
		},
		{
			name: "document text has wrong wire type",
			data: appendProtoBytesField(nil, 2, appendProtoVarintField(nil, 5, 1)),
		},
		{
			name: "document position encoding has wrong wire type",
			data: appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 6, []byte{1})),
		},
		{
			name: "legacy range has unsupported wire type",
			data: appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 2, appendProtoVarint(nil, 1<<3|1))),
		},
		{
			name: "single line range has wrong wire type",
			data: appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 8, []byte{1}))),
		},
		{
			name: "multi line range has wrong wire type",
			data: appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 2, appendProtoBytesField(nil, 9, []byte{1}))),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := DecodeSCIPProtobuf(test.data); err == nil {
				t.Fatal("DecodeSCIPProtobuf() succeeded for malformed position fields")
			}
		})
	}
}

func TestDecodeSCIPOccurrenceAcceptsUnpackedLegacyRangeAndSkipsUnknownField(t *testing.T) {
	data := appendProtoVarintField(nil, 1, 2)
	data = appendProtoVarintField(data, 1, 3)
	data = appendProtoVarintField(data, 1, 2)
	data = appendProtoVarintField(data, 1, 8)
	data = appendProtoVarintField(data, 15, 1)

	occurrence, err := decodeSCIPOccurrence(data)
	if err != nil {
		t.Fatalf("decodeSCIPOccurrence() error = %v", err)
	}
	if got, want := occurrence.Range, []int32{2, 3, 2, 8}; !reflect.DeepEqual(got, want) {
		t.Fatalf("occurrence range = %v, want %v", got, want)
	}
}
