package scipclient

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
)

// TestSCIPOccurrenceStartPosition verifies line conversion and optional columns.
func TestSCIPOccurrenceStartPosition(t *testing.T) {
	tests := []struct {
		name       string
		rangeValue []int32
		line       int
		column     int
		hasColumn  bool
	}{
		{name: "complete", rangeValue: []int32{4, 7, 4, 10}, line: 5, column: 8, hasColumn: true},
		{name: "line only", rangeValue: []int32{4}, line: 5},
		{name: "missing", line: 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			occurrence := &SCIPOccurrence{Range: test.rangeValue}
			if got := occurrence.StartLine(); got != test.line {
				t.Fatalf("StartLine() = %d, want %d", got, test.line)
			}
			character, ok := occurrence.StartCharacter()
			column, legacyOK := occurrence.StartColumn()
			wantCharacter := test.column - basetypes.SourceColumnBase
			if !test.hasColumn {
				wantCharacter = 0
			}
			if character != wantCharacter || ok != test.hasColumn || column != test.column || legacyOK != test.hasColumn {
				t.Fatalf("StartCharacter() = %d, %t; legacy StartColumn() = %d, %t, want %d, %t", character, ok, column, legacyOK, wantCharacter, test.hasColumn)
			}
		})
	}
}

func TestSCIPOccurrenceRangePositionsRejectsMalformedRanges(t *testing.T) {
	for _, test := range []struct {
		name       string
		rangeValue []int32
	}{
		{name: "missing end", rangeValue: []int32{0, 1}},
		{name: "negative character", rangeValue: []int32{0, -1, 0, 1}},
		{name: "reversed lines", rangeValue: []int32{1, 0, 0, 1}},
		{name: "reversed characters", rangeValue: []int32{0, 2, 0, 1}},
		{name: "unsupported arity", rangeValue: []int32{0, 1, 0, 2, 3}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, _, _, ok := (&SCIPOccurrence{Range: test.rangeValue}).RangePositions(); ok {
				t.Fatalf("RangePositions() accepted malformed range %v", test.rangeValue)
			}
		})
	}
}

func TestSCIPOccurrenceRangePositionsAcceptsLegacyThreePartRange(t *testing.T) {
	startLine, startCharacter, endLine, endCharacter, ok := (&SCIPOccurrence{Range: []int32{2, 3, 7}}).RangePositions()
	if !ok || startLine != 2 || startCharacter != 3 || endLine != 2 || endCharacter != 7 {
		t.Fatalf("RangePositions() = %d,%d,%d,%d,%t, want 2,3,2,7,true", startLine, startCharacter, endLine, endCharacter, ok)
	}

	var nilOccurrence *SCIPOccurrence
	if _, _, _, _, ok := nilOccurrence.RangePositions(); ok {
		t.Fatal("RangePositions() accepted a nil occurrence")
	}
}
