package health

import (
	"testing"

	"github.com/winezer0/semantic/semtypes"
)

func TestCheck_GoVersion_ExpectOutput(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: "go"}}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("go version check failed: %v", err)
	}
}

func TestCheck_GoVersion_DefaultFallback(t *testing.T) {
	err := Check("go", nil, "")
	if err != nil {
		t.Fatalf("go default fallback check failed: %v", err)
	}
}

func TestCheck_NonexistentBinary(t *testing.T) {
	err := Check("__nonexistent_binary_xyz__", nil, "")
	if err == nil {
		t.Fatal("expected error for nonexistent binary")
	}
}

func TestCheck_ExpectOutputMismatch(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: "GOPLS"}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected keyword mismatch error")
	}
}

func TestCheck_UnexpectedOutput_Blacklist(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, UnexpectedOutput: "go"}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected blacklist mismatch error")
	}
}

func TestCheck_ExitCodeOnly(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}}}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("go version exit-only check failed: %v", err)
	}
}

func TestCheck_OS_Supported(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}}, OS: []string{"windows", "linux", "darwin"}}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("go version OS supported check failed: %v", err)
	}
}

func TestCheck_OS_Unsupported(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}}, OS: []string{"__unsupported_os__"}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected unsupported OS error")
	}
}

// ── Prefix syntax tests ──

func TestCheck_ExpectOutput_RegexPrefix(t *testing.T) {
	// go version outputs something like "go version go1.22.0 windows/amd64", version is numeric.
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:go\d+\.\d+`}}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("go version regex check failed: %v", err)
	}
}

func TestCheck_ExpectOutput_RegexMismatch(t *testing.T) {
	// go version does not contain "GOPLS" → regex should not match.
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:GOPLS`}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected regex mismatch error")
	}
}

func TestCheck_UnexpectedOutput_RegexPrefix(t *testing.T) {
	// Blacklist regex: go output always contains "go" → should match.
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, UnexpectedOutput: `regex:go`}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected regex blacklist match error")
	}
}

func TestCheck_ExpectOutput_StringPrefix(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: "string:go"}}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("go version string: prefix check failed: %v", err)
	}
}

func TestCheck_ExpectOutput_BadRegex(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: `regex:[invalid`}}}
	err := Check("go", specs, "")
	if err == nil {
		t.Fatal("expected invalid regex error")
	}
}

// ── Strategy dispatch tests ──

func TestCheck_CommandStrategyStillWorks(t *testing.T) {
	specs := []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"version"}, ExpectOutput: "go"}, Strategy: semtypes.HealthCheckCMD}}
	err := Check("go", specs, "")
	if err != nil {
		t.Fatalf("command strategy health check failed: %v", err)
	}
}

