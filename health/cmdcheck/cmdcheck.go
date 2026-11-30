// Package cmdcheck provides health check sub-functionality based on command-line execution.
// Called by the health package, responsible for executing commands, validating output, matching patterns, and other low-level operations.
package cmdcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/winezer0/processkit/processrunner"
)

const (
	commandCleanupDeadlineMessage    = "command cleanup deadline exceeded; cleanup owner retained"
	processCleanupUnconfirmedMessage = "process %d cleanup not confirmed: %w"
)

// ErrUnsupported sentinel value: indicates the binary started but does not support this argument, caller should try next strategy.
var ErrUnsupported = errors.New("HEALTHCHECK_UNSUPPORTED_ARG")

// unsupportedArgPatterns matches output patterns indicating "binary started but does not support this argument".
var unsupportedArgPatterns = []string{
	"flag provided but not defined",
	"Connection input stream is not set",
	"unknown option",
	"unrecognized",
	"unrecognized option",
}

// synchronizedBuffer permits timeout-path output inspection while os/exec's
// output reader is copying child output.
type synchronizedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *synchronizedBuffer) Write(value []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(value)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// isUnsupportedArgError determines whether the error is solely due to the tool not supporting the argument format.
func isUnsupportedArgError(err error) bool {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return false
	}
	if exitErr.ExitCode() == 2 {
		return true
	}
	stderr := string(exitErr.Stderr)
	for _, p := range unsupportedArgPatterns {
		if strings.Contains(stderr, p) {
			return true
		}
	}
	return false
}

// MatchPattern selects the matching method based on prefix syntax.
//
//	"regex:<expr>" → regexp.MatchString
//	"string:<sub>" → strings.Contains (explicit substring)
//	"<anything>"   → strings.Contains (default substring, backward compatible)
//
// ok indicates whether the pattern matches; err is non-nil only when regex compilation fails.
func MatchPattern(output, pattern string) (bool, error) {
	if after, found := strings.CutPrefix(pattern, "regex:"); found {
		re, err := regexp.Compile(after)
		if err != nil {
			return false, err
		}
		return re.MatchString(output), nil
	}
	p := pattern
	if after, found := strings.CutPrefix(p, "string:"); found {
		p = after
	}
	return strings.Contains(output, p), nil
}

// TryRunCmd runs a command check, validating exit code and allow/deny patterns.
// If the process does not exit after timeout, it is killed and the already-captured output is used for validation.
// Cleanup and pipe draining finish before output matching or success is returned.
func TryRunCmd(command string, args []string, expectOutput, unexpectedOutput string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	return Check(ctx, Request{Invocation: processrunner.Invocation{Name: command, Binary: command, Args: args}, ExpectOutput: expectOutput, UnexpectedOutput: unexpectedOutput})
}

// Request configures one command check without changing the compatibility entry point.
type Request struct {
	Invocation       processrunner.Invocation
	ExpectOutput     string
	UnexpectedOutput string
}

// Check checks a managed invocation and preserves matching and execution errors.
func Check(ctx context.Context, request Request) error {
	command, args := request.Invocation.Binary, request.Invocation.Args
	expectOutput, unexpectedOutput := request.ExpectOutput, request.UnexpectedOutput

	var buf synchronizedBuffer
	request.Invocation.Stdout, request.Invocation.Stderr = &buf, &buf
	handle, err := processrunner.Start(ctx, request.Invocation, processrunner.RunOptions{})
	if err != nil {
		if isUnsupportedArgError(err) {
			return ErrUnsupported
		}
		return err
	}
	waitCtx, cancelWait := context.WithTimeout(context.WithoutCancel(ctx), cleanupWaitBudget(ctx))
	defer cancelWait()
	result, waitErr := handle.Wait(waitCtx)
	if waitCtx.Err() != nil {
		handle.Stop()
		return errors.Join(waitErr, errors.New(commandCleanupDeadlineMessage))
	}
	if cleanupErr := handle.CleanupError(); cleanupErr != nil {
		return errors.Join(waitErr, cleanupErr)
	}
	timedOut := result.StopReason == processrunner.StopDeadline
	if result.StopReason == processrunner.StopCanceled {
		return waitErr
	}

	output := buf.String()
	argStr := strings.Join(args, " ")

	// If ExpectOutput / UnexpectedOutput is configured, match keywords first (regardless of exit code).
	// Many LSP binaries exit with non-zero code when --version is used without stdio, but the output still contains valid information.
	hasKeyword := expectOutput != "" || unexpectedOutput != ""

	// ExpectOutput: supports prefix regex: / string: / default substring.
	if expectOutput != "" {
		ok, err := MatchPattern(output, expectOutput)
		if err != nil {
			return fmt.Errorf("%s %s: invalid expect pattern %q: %w", command, argStr, expectOutput, err)
		}
		if !ok {
			return fmt.Errorf("%s %s: expected pattern %q not matched in output",
				command, argStr, expectOutput)
		}
	}

	// UnexpectedOutput: supports prefix regex: / string: / default substring.
	if unexpectedOutput != "" {
		ok, err := MatchPattern(output, unexpectedOutput)
		if err != nil {
			return fmt.Errorf("%s %s: invalid unexpected pattern %q: %w", command, argStr, unexpectedOutput, err)
		}
		if ok {
			return fmt.Errorf("%s %s: unexpected pattern %q matched in output",
				command, argStr, unexpectedOutput)
		}
	}

	// Keyword matched successfully (or passed blacklist check), considered healthy even if exit code is non-zero.
	if hasKeyword {
		return nil
	}

	// No keyword configured → exit code determines success/failure.
	if waitErr != nil && !timedOut {
		if isUnsupportedArgError(waitErr) {
			return ErrUnsupported
		}
		return fmt.Errorf("%s %s: %w (output: %s)", command, argStr, waitErr, strings.TrimSpace(output))
	}

	return nil
}

// QuickStart starts the binary briefly (stdin closed); if the process doesn't exit within the grace period, it's considered healthy.
func QuickStart(command string, execTimeout, grace time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return QuickStartContext(ctx, processrunner.Invocation{Name: command, Binary: command}, grace)
}

// QuickStartContext performs a cancellable liveness check using one managed tree.
func QuickStartContext(ctx context.Context, invocation processrunner.Invocation, grace time.Duration) error {
	command := invocation.Binary
	handle, err := processrunner.Start(ctx, invocation, processrunner.RunOptions{})
	if err != nil {
		return fmt.Errorf("%s: start failed: %w", command, err)
	}
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-handle.Done():
		_, err := handle.Wait(context.Background())
		if err != nil {
			return fmt.Errorf("%s exited immediately: %w", command, err)
		}
		return fmt.Errorf("%s exited immediately with code 0", command)
	case <-ctx.Done():
		return errors.Join(ctx.Err(), stopAndWait(handle))
	case <-timer.C:
		return stopAndWait(handle)
	}
}

// cleanupWaitBudget reserves an independent bounded interval beyond execution.
func cleanupWaitBudget(ctx context.Context) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return max(time.Until(deadline), 0) + 20*time.Second
	}
	return 20 * time.Second
}

// stopAndWait returns success only after the managed tree has completed cleanup.
func stopAndWait(handle *processrunner.Handle) error {
	handle.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := handle.Wait(ctx)
	if ctx.Err() != nil {
		return fmt.Errorf(processCleanupUnconfirmedMessage, handle.Snapshot().PID, err)
	}
	return handle.CleanupError()
}
