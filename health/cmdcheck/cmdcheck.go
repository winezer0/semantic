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
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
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
// pipe-copy goroutine is still draining child output.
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

// killProcess forcefully terminates a process started by cmd and all its child processes.
// On Windows, Process.Kill() only terminates the direct process; Java and other grandchild
// processes survive and continue holding pipes, requiring an additional taskkill /T to kill the process tree.
func killProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if runtime.GOOS == "windows" && pid > 0 {
		// /T = process tree, /F = force.
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
	}
	_ = cmd.Process.Kill()
}

// TryRunCmd runs a command check, validating exit code and allow/deny patterns.
// If the process does not exit after timeout, it is killed and the already-captured output is used for validation.
// On Windows, Wait() may block indefinitely after kill (child processes holding pipes),
// so the timeout path uses buffered output directly without waiting for Wait().
func TryRunCmd(command string, args []string, expectOutput, unexpectedOutput string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command, args...)

	// Merge stdout and stderr into the same buffer to avoid Windows .cmd wrapper
	// pipe redirection issues (cmd.Stderr = cmd.Stdout cannot penetrate to child process node.exe).
	var buf synchronizedBuffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		if isUnsupportedArgError(err) {
			return ErrUnsupported
		}
		return err
	}

	// Unblock Wait(): on Windows, the platform layer may wait for pipe closure before
	// WaitForSingleObject; use goroutine + select to avoid blocking the main flow.
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	var waitErr error
	var timedOut bool
	select {
	case waitErr = <-waitDone:
		// Normal exit.
	case <-ctx.Done():
		// Timeout → async kill process tree, don't wait for Wait() return.
		timedOut = true
		go func() {
			killProcess(cmd)
			// Provide exit path for Wait goroutine to prevent permanent leak.
			select {
			case <-waitDone:
			case <-time.After(5 * time.Second):
			}
		}()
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

	cmd := exec.CommandContext(ctx, command)
	cmd.Stdin = nil

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: start failed: %w", command, err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s exited immediately: %w", command, err)
		}
		return fmt.Errorf("%s exited immediately with code 0", command)
	case <-time.After(grace):
		_ = cmd.Process.Kill()
		<-done
		return nil
	}
}

