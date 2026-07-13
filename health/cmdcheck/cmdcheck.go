// Package cmdcheck 提供基于命令行执行的健康检测子功能。
// 被 health 包调用，负责执行命令、校验输出、匹配模式等底层操作。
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
	"time"
)

// ErrUnsupported 哨兵值：表示二进制启动了但不支持该参数，调用方应尝试下一策略。
var ErrUnsupported = errors.New("HEALTHCHECK_UNSUPPORTED_ARG")

// unsupportedArgPatterns 匹配"二进制启动了但不支持该参数"的输出模式。
var unsupportedArgPatterns = []string{
	"flag provided but not defined",
	"Connection input stream is not set",
	"unknown option",
	"unrecognized",
	"unrecognized option",
}

// isUnsupportedArgError 判断错误是否仅因工具不支持该参数格式。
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

// MatchPattern 根据前缀语法选择匹配方式。
//
//	"regex:<expr>" → regexp.MatchString
//	"string:<sub>" → strings.Contains（显式子串）
//	"<anything>"   → strings.Contains（默认子串，向后兼容）
//
// ok 表示模式是否匹配；err 仅在正则编译失败时非 nil。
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

// killProcess 强制终止 cmd 启动的进程及其所有子进程。
// 在 Windows 上，Process.Kill() 只终止直接进程，Java 等孙进程会存活并继续持有管道，
// 因此需要额外调用 taskkill /T 杀进程树。
func killProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if runtime.GOOS == "windows" && pid > 0 {
		// /T = 进程树, /F = 强制
		_ = exec.Command("taskkill", "/F", "/T", "/PID", strconv.Itoa(pid)).Run()
	}
	_ = cmd.Process.Kill()
}

// TryRunCmd 执行一次命令检测，校验 exit code 和黑白名单。
// 若进程在超时后未退出，会主动 kill 进程并用已捕获的输出做检测。
// Windows 上 kill 后 Wait() 可能无限阻塞（子进程持有管道），
// 因此超时路径直接使用缓冲区输出而不等待 Wait()。
func TryRunCmd(command string, args []string, expectOutput, unexpectedOutput string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command, args...)

	// 将 stdout 和 stderr 合并写入同一 buffer，避免 Windows .cmd 包装器
	// 的 pipe 重定向问题（cmd.Stderr = cmd.Stdout 无法穿透到孙进程 node.exe）。
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	if err := cmd.Start(); err != nil {
		if isUnsupportedArgError(err) {
			return ErrUnsupported
		}
		return err
	}

	// 取消 Wait() 的阻塞：在 Windows 上，平台层可能在 WaitForSingleObject 前
	// 等待管道关闭；仅用 goroutine + select 避免 Wait 阻塞主流程。
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	var waitErr error
	var timedOut bool
	select {
	case waitErr = <-waitDone:
		// 正常退出
	case <-ctx.Done():
		// 超时 → 异步杀进程树，不等待 Wait() 返回
		timedOut = true
		go func() {
			killProcess(cmd)
			// 为 Wait goroutine 提供退出路径，避免永久泄露
			select {
			case <-waitDone:
			case <-time.After(5 * time.Second):
			}
		}()
	}

	output := buf.String()
	argStr := strings.Join(args, " ")

	// 若配置了 ExpectOutput / UnexpectedOutput，优先匹配关键字（不管 exit code）。
	// 很多 LSP 二进制在无 stdio 时 --version 会以非零码退出但输出仍含有效信息。
	hasKeyword := expectOutput != "" || unexpectedOutput != ""

	// ExpectOutput: 支持前缀 regex: / string: / 默认子串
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

	// UnexpectedOutput: 支持前缀 regex: / string: / 默认子串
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

	// 关键字已匹配成功（或成功通过黑名单检测），即使 exit code 非 0 也视为健康
	if hasKeyword {
		return nil
	}

	// 没有配置关键字 → exit code 决定成败
	if waitErr != nil && !timedOut {
		if isUnsupportedArgError(waitErr) {
			return ErrUnsupported
		}
		return fmt.Errorf("%s %s: %w (output: %s)", command, argStr, waitErr, strings.TrimSpace(output))
	}

	return nil
}

// QuickStart 短时启动二进制（关闭 stdin），若进程在 grace 时间内不退出则视为健康。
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
