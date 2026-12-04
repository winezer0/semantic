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
