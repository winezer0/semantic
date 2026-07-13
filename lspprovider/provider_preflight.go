package lspprovider

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"go.uber.org/zap"
)

// runPreflights 按顺序执行 Provider 配置声明的启动前预检任务。
func (p *Provider) runPreflights(workspaceRoot string) error {
	if p == nil || p.spec == nil || len(p.spec.Preflights) == 0 {
		return nil
	}
	for _, name := range p.spec.Preflights {
		if err := p.runPreflight(workspaceRoot, name); err != nil {
			return err
		}
	}
	return nil
}

// runPreflight 执行单个具名预检任务。
func (p *Provider) runPreflight(workspaceRoot, name string) error {
	switch strings.TrimSpace(name) {
	case "":
		return nil
	case "cargo-check":
		return p.runCargoCheckPreflight(workspaceRoot)
	default:
		return fmt.Errorf("lsp preflight %q: unsupported", name)
	}
}

// runCargoCheckPreflight 在 Rust 工作区存在 Cargo.toml 时预先执行 cargo check。
func (p *Provider) runCargoCheckPreflight(workspaceRoot string) error {
	manifest := filepath.Join(workspaceRoot, "Cargo.toml")
	if _, err := os.Stat(manifest); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("cargo-check preflight: stat Cargo.toml: %w", err)
	}
	if _, err := exec.LookPath("cargo"); err != nil {
		return fmt.Errorf("cargo-check preflight: cargo not found: %w", err)
	}
	cmd := exec.Command("cargo", "check", "--quiet")
	cmd.Dir = workspaceRoot
	cmd.Env = os.Environ()
	if p != nil && len(p.env) > 0 {
		cmd.Env = append(cmd.Env, p.env...)
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		trimmed := strings.TrimSpace(string(output))
		if trimmed == "" {
			return fmt.Errorf("cargo-check preflight: %w", err)
		}
		return fmt.Errorf("cargo-check preflight: %w: %s", err, trimmed)
	}
	if p != nil && p.logger != nil {
		p.logger.Debug("preflight completed", zap.String("name", "cargo-check"), zap.String("workspace_root", workspaceRoot))
	}
	return nil
}
