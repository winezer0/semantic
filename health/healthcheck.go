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
	"context"
	"errors"
	"fmt"
	"runtime"
	"time"

	"github.com/winezer0/processkit/processrunner"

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
	return CheckWithEnvironment(command, specs, absRoot, nil)
}

// CheckTimeout health detection with timeout control.
// absRoot: project root directory path, passed to lspcheck for project config file validation
// execTimeout: timeout for a single exec call
// startGrace: observation window for short-lived startup liveness test
func CheckTimeout(command string, specs []semtypes.HealthCheckSpec, absRoot string, execTimeout, startGrace time.Duration) error {
	if len(specs) > 0 {
		return checkExplicit(command, specs, absRoot, explicitTimeouts{command: execTimeout, lsp: execTimeout}, nil)
	}
	return checkFallback(fallbackRequest{command: command}, execTimeout, startGrace)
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
func checkExplicit(command string, specs []semtypes.HealthCheckSpec, absRoot string, timeouts explicitTimeouts, env []string) error {
	for _, s := range specs {
		if !isOSSupported(s.OS) {
			return fmt.Errorf("%s: unsupported os %s for health check", command, runtime.GOOS)
		}
		switch s.Strategy {
		case semtypes.HealthCheckLSP:
			lsp := &semtypes.LSPHealthCheckSpec{}
			if s.LSP != nil {
				*lsp = *s.LSP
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
			if err := lspcheck.CheckTimeout(command, args, env, lsp, nil, timeouts.lsp); err == nil {
				return nil
			} else {
				return err
			}
		default:
			args, expectOutput, unexpectedOutput := s.GetCMDSpecs()
			ctx, cancel := context.WithTimeout(context.Background(), timeouts.command)
			environment, err := processrunner.ParseEnvironment(env)
			if err != nil {
				cancel()
				return err
			}
			err = cmdcheck.Check(ctx, cmdcheck.Request{Invocation: processrunner.Invocation{Binary: command, Args: args, Environment: environment, Directory: absRoot}, ExpectOutput: expectOutput, UnexpectedOutput: unexpectedOutput})
			cancel()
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
// CheckWithEnvironment probes the same effective environment as the language service.
func CheckWithEnvironment(command string, specs []semtypes.HealthCheckSpec, absRoot string, env []string) error {
	if len(specs) > 0 {
		return checkExplicit(command, specs, absRoot, explicitTimeouts{command: 3 * time.Second, lsp: lspcheck.DefaultMaxLSPTimeout}, env)
	}
	return checkFallback(fallbackRequest{command: command, env: env, root: absRoot}, 3*time.Second, 300*time.Millisecond)
}

// explicitTimeouts separates command defaults from heavyweight protocol startup.
type explicitTimeouts struct {
	command time.Duration
	lsp     time.Duration
}

type fallbackRequest struct {
	command string
	env     []string
	root    string
}

// checkFallback executes the shared command cascade with effective process settings.
func checkFallback(request fallbackRequest, execTimeout, startGrace time.Duration) error {
	environment, err := processrunner.ParseEnvironment(request.env)
	if err != nil {
		return err
	}
	invocation := processrunner.Invocation{Binary: request.command, Environment: environment, Directory: request.root}
	for _, args := range [][]string{{"--version"}, {"version"}} {
		invocation.Args = args
		ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
		err := cmdcheck.Check(ctx, cmdcheck.Request{Invocation: invocation})
		cancel()
		if err == nil {
			return nil
		}
	}
	invocation.Args = nil
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return cmdcheck.QuickStartContext(ctx, invocation, startGrace)
}
