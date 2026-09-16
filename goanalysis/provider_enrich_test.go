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

func TestAppendExternalDiagnosticsReportsMissingPackageMetadata(t *testing.T) {
	result := &semtypes.EnrichResult{}
	appendExternalDiagnostics(result, &externalsAttribution{missingPkgInfo: 2, missingColumns: 1, claimFailures: map[enrich.ClaimFailure]int{enrich.ClaimFailureAmbiguousSite: 3}})
	if len(result.Diagnostics) != 1 || result.Diagnostics[0] != "go analysis skipped 2 external symbols because package metadata was unavailable" {
		t.Fatalf("diagnostics = %#v", result.Diagnostics)
	}
	if result.DiagnosticCounts[diagnosticMissingPackageInfo] != 2 {
		t.Fatalf("diagnostic counts = %#v", result.DiagnosticCounts)
	}
	if result.DiagnosticCounts[diagnosticMissingSourceColumn] != 1 || result.DiagnosticCounts[diagnosticClaimFailurePrefix+string(enrich.ClaimFailureAmbiguousSite)] != 3 {
		t.Fatalf("claim diagnostic counts = %#v", result.DiagnosticCounts)
	}
}
