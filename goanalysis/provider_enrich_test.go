package goanalysis

import (
	"testing"

	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/semtypes"
)

// TestAppendTypeCandidateDiagnostics verifies truncation is reported at run scope.
func TestAppendTypeCandidateDiagnostics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		rejected int
		want     []string
	}{
		{name: "no truncation"},
		{name: "truncated", rejected: 3, want: []string{"semantic type candidate limit rejected 3 candidates"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := &semtypes.EnrichResult{}
			appendTypeCandidateDiagnostics(result, enrich.TypeCandidateBatchResult{Rejected: test.rejected})
			if len(result.Diagnostics) != len(test.want) {
				t.Fatalf("diagnostics = %#v, want %#v", result.Diagnostics, test.want)
			}
			for index := range test.want {
				if result.Diagnostics[index] != test.want[index] {
					t.Fatalf("diagnostics = %#v, want %#v", result.Diagnostics, test.want)
				}
			}
		})
	}
}
