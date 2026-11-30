package health

import (
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/winezer0/semantic/semtypes"
)

// TestCheckEffectiveEnvironment verifies the real adapter uses configured process settings.
func TestCheckEffectiveEnvironment(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	if body, err := exec.Command("go", "build", "-o", binary, "../../vulndemo/others/process-lifecycle/main.go").CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, body)
	}
	root := t.TempDir()
	if err := CheckWithEnvironment(binary, nil, root, []string{"PROCESS_LIFECYCLE_MODE=output"}); err != nil {
		t.Fatal(err)
	}
	for _, env := range [][]string{{"missing-separator"}, {"=invalid"}} {
		if err := CheckWithEnvironment(binary, nil, root, env); err == nil {
			t.Fatal("invalid environment accepted")
		}
	}
	specs := []semtypes.HealthCheckSpec{{Strategy: semtypes.HealthCheckLSP, LSP: &semtypes.LSPHealthCheckSpec{}, CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"-mode", "lsp"}}}}
	if err := CheckWithEnvironment(binary, specs, root, []string{"PROCESS_LIFECYCLE_MODE=lsp"}); err != nil {
		t.Fatal(err)
	}
	if specs[0].LSP.WorkspaceRoot != "" {
		t.Fatal("probe mutated shared workspace config")
	}
	if err := CheckTimeout("fixture-missing", []semtypes.HealthCheckSpec{{Strategy: semtypes.HealthCheckLSP}}, root, time.Millisecond, time.Millisecond); err == nil {
		t.Fatal("missing LSP accepted")
	}
	missing := []semtypes.HealthCheckSpec{{Strategy: semtypes.HealthCheckLSP, LSP: &semtypes.LSPHealthCheckSpec{ProjectConfigFiles: []string{"absent-config"}}}}
	if err := CheckWithEnvironment(binary, missing, root, nil); err == nil {
		t.Fatal("missing project config accepted")
	}
	if err := CheckWithEnvironment(binary, []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{}}}, root, []string{"bad"}); err == nil {
		t.Fatal("invalid command environment accepted")
	}
}
