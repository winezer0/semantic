package testsemmgr

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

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
		}
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"edge", "empty", "error"} {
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
