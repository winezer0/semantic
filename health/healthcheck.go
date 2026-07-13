// Package healthcheck 提供通用的二进制可用性检测工具。
//
// 与 exec.LookPath 仅检查文件存在不同，本包会实际执行二进制并检查输出，
// 可捕获运行时依赖缺失（Java 版本不匹配、Node 模块 SyntaxError 等）。
//
// 典型用法：
//
//	specs := []semtypes.HealthCheckSpec{{Args: "--version", ExpectOutput: "clangd"}}
//	err := healthcheck.Check("clangd", specs)
//
// specs 为空时走默认三级级联探测：
//
//	--version → version 子命令 → 短时启动存活测试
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

// Check 执行健康检测。
// 若 specs 非空，依次尝试每个 entry：
//   - command 策略：exec exit 0 → 检查 ExpectOutput/UnexpectedOutput（若设置）
//   - lsp 策略：通过 LSP initialize/initialized 握手判断可用性
//   - ExpectOutput / UnexpectedOutput 支持前缀语法指定匹配模式：
//     "regex:"   正则匹配，如 "regex:gopls v\d+\.\d+"
//     "string:"  子串匹配（显式声明）
//     (无前缀)   默认子串匹配，向后兼容
//   - 两者都空 → exit 0 即视为健康
//
// 若 specs 为空，走默认三级级联探测：--version → version → 短时启动存活测试。
// 返回 nil 表示健康，非 nil 为具体错误信息。
func Check(command string, specs []semtypes.HealthCheckSpec) error {
	return CheckTimeout(command, specs, 3*time.Second, 300*time.Millisecond)
}

// CheckTimeout 带超时控制的健康检测。
// execTimeout: 单次 exec 调用的超时时间
// startGrace: 短时启动存活测试的观察窗口
func CheckTimeout(command string, specs []semtypes.HealthCheckSpec, execTimeout, startGrace time.Duration) error {
	if len(specs) > 0 {
		return checkExplicit(command, specs, execTimeout)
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

// checkExplicit 按 specs 指定的检测项逐个尝试。
func checkExplicit(command string, specs []semtypes.HealthCheckSpec, timeout time.Duration) error {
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

// checkFallback 默认三级级联：--version → version → 短时启动
func checkFallback(command string, execTimeout, startGrace time.Duration) error {
	if err := cmdcheck.TryRunCmd(command, []string{"--version"}, "", "", execTimeout); err == nil {
		return nil
	}
	if err := cmdcheck.TryRunCmd(command, []string{"version"}, "", "", execTimeout); err == nil {
		return nil
	}
	return cmdcheck.QuickStart(command, execTimeout, startGrace)
}
