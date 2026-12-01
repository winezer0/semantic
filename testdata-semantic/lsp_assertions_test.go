package testsemmgr

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// TestLSPAssertionsRejectSemanticFailures verifies failures cannot become successful skips.
func TestLSPAssertionsRejectSemanticFailures(t *testing.T) {
	if scenario := os.Getenv("LSP_ASSERTION_PROBE"); scenario != "" {
		switch scenario {
		case "edge":
			requireLSPEdge(t, memstore.NewMemoryStore(nil, nil), edgeMatch{})
		case "empty":
			requireLSPResults(t, nil, nil)
		case "error":
			requireLSPResults(t, nil, errors.New("probe enrichment error"))
		case "ast", "provider":
			origin, provider := basetypes.OriginASTResolved, "fixture"
			if scenario == "provider" {
				origin, provider = basetypes.OriginLSPResolved, "wrong-provider"
			}
			graph, match := assertionEvidenceGraph(origin, provider)
			requireLSPConfirmedEdge(t, graph, match, "fixture")
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"edge", "empty", "error", "ast", "provider"} {
		t.Run(scenario, func(t *testing.T) {
			command := exec.Command(executable, "-test.run=^TestLSPAssertionsRejectSemanticFailures$", "-test.v")
			command.Env = append(os.Environ(), "LSP_ASSERTION_PROBE="+scenario)
			output, err := command.CombinedOutput()
			if err == nil || !strings.Contains(string(output), "--- FAIL:") || strings.Contains(string(output), "--- SKIP:") {
				t.Fatalf("expected semantic failure, got error=%v output=%s", err, output)
			}
		})
	}
}

// TestLSPAssertionsAcceptSemanticEvidence accepts both valid LSP evidence forms.
func TestLSPAssertionsAcceptSemanticEvidence(t *testing.T) {
	for _, origin := range []string{basetypes.OriginLSPResolved, basetypes.OriginLSPDispatch} {
		t.Run(origin, func(t *testing.T) {
			graph, match := assertionEvidenceGraph(origin, "fixture")
			requireLSPConfirmedEdge(t, graph, match, "fixture")
		})
	}
}

// assertionEvidenceGraph constructs an isolated graph for provenance assertions.
func assertionEvidenceGraph(origin, provider string) (memstore.ContextStore, edgeMatch) {
	from := basetypes.ToNode{NodeKind: basetypes.KindType, Name: "From", FilePath: "from.ts", Language: "typescript", IsResolved: true}.ToNodeID()
	to := basetypes.ToNode{NodeKind: basetypes.KindInterface, Name: "To", FilePath: "to.ts", Language: "typescript", IsResolved: true}.ToNodeID()
	edge := &basetypes.Edge{From: from, To: to, Kind: basetypes.EdgeImplements, Origin: origin, Meta: map[string]any{basetypes.MetaSemanticSource: provider}}
	graph := memstore.NewMemoryStore(nil, []*basetypes.Edge{edge})
	return graph, edgeMatch{FromName: "From", FromFile: "from.ts", ToName: "To", ToFile: "to.ts", Kind: basetypes.EdgeImplements}
}
