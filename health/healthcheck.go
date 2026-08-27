// Package healthcheck provides general binary availability detection utilities.
//
// Unlike exec.LookPath which only checks file existence, this package actually executes
// the binary and inspects its output, capturing runtime dependency issues (Java version
// mismatch, Node module SyntaxError, etc.).
//
// Typical usage:
//
//	specs := []semtypes.HealthCheckSpec{{Args: "--version", ExpectOutput: "clangd"}}
//	err := healthcheck.Check("clangd", specs)
//
// When specs is empty, a default three-level cascade probe is used:
//
//	--version → version subcommand → short-lived startup liveness check
package health

import (
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/winezer0/semantic/health/cmdcheck"
	"github.com/winezer0/semantic/health/lspcheck"
	"github.com/winezer0/semantic/semtypes"
)

// Check performs health detection.
// If specs is non-empty, each entry is tried in order:
//   - command strategy: exec exit 0 → check ExpectOutput/UnexpectedOutput (if set)
//   - lsp strategy: determine availability via LSP initialize/initialized handshake
//   - ExpectOutput / UnexpectedOutput support prefix syntax for matching mode:
//     "regex:"   regex matching, e.g. "regex:gopls v\d+\.\d+"
//     "string:"  substring matching (explicit declaration)
//     (no prefix) default substring matching, backward compatible
//   - Both empty → exit 0 is considered healthy
//
// absRoot is the project root path, passed to lspcheck for project config file validation.
// If specs is empty, uses the default three-level cascade probe: --version → version → short-lived startup liveness test.
// Returns nil if healthy, non-nil for specific error information.
func Check(command string, specs []semtypes.HealthCheckSpec, absRoot string) error {
	return CheckTimeout(command, specs, absRoot, 3*time.Second, 300*time.Millisecond)
}

// CheckTimeout health detection with timeout control.
// absRoot: project root directory path, passed to lspcheck for project config file validation
// execTimeout: timeout for a single exec call
// startGrace: observation window for short-lived startup liveness test
func CheckTimeout(command string, specs []semtypes.HealthCheckSpec, absRoot string, execTimeout, startGrace time.Duration) error {
	if len(specs) > 0 {
		return checkExplicit(command, specs, absRoot, execTimeout)
	}
	return checkFallback(command, execTimeout, startGrace)
}

func isOSSupported(supportedOS []string) bool {
	if len(supportedOS) == 0 {
		return true
	}
	for _, os := range supportedOS {
		if os == runtime.GOOS {
			return true
		}
	}
	return false
}

// checkExplicit tries each detection item specified in specs one by one.
// For LSP strategy, project config file static check is done before initiating connection (fast fail, zero cost).
func checkExplicit(command string, specs []semtypes.HealthCheckSpec, absRoot string, timeout time.Duration) error {
	for _, s := range specs {
		if !isOSSupported(s.OS) {
			return fmt.Errorf("%s: unsupported os %s for health check", command, runtime.GOOS)
		}
		switch s.Strategy {
		case semtypes.HealthCheckLSP:
			lsp := s.LSP
			if lsp == nil {
				lsp = &semtypes.LSPHealthCheckSpec{}
			}
			// Inject absRoot into LSP spec's workspace path.
			if absRoot != "" && lsp.WorkspaceRoot == "" {
				lsp.WorkspaceRoot = absRoot
			}
			// Static project file check: verify before LSP handshake to avoid pointless waiting.
			if err := lspcheck.CheckProjectConfigFiles(lsp, absRoot); err != nil {
				return err
			}
			args := s.GetCMDArgs()
			if err := lspcheck.CheckTimeout(command, args, nil, lsp, nil, timeout); err == nil {
				return nil
			} else {
				return err
			}
		default:
			args, expectOutput, unexpectedOutput := s.GetCMDSpecs()
			err := cmdcheck.TryRunCmd(command, args, expectOutput, unexpectedOutput, timeout)
			if err == nil {
				return nil
			}
			if errors.Is(err, cmdcheck.ErrUnsupported) {
				continue
			}
			return err
		}
	}
	return fmt.Errorf("%s: all health check strategies failed", command)
}

// checkFallback default three-level cascade: --version → version → short-lived startup.
func checkFallback(command string, execTimeout, startGrace time.Duration) error {
	if err := cmdcheck.TryRunCmd(command, []string{"--version"}, "", "", execTimeout); err == nil {
		return nil
	}
	if err := cmdcheck.TryRunCmd(command, []string{"version"}, "", "", execTimeout); err == nil {
		return nil
	}
	return cmdcheck.QuickStart(command, execTimeout, startGrace)
}

