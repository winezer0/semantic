package lspprovider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/processkit/processrunner"
)

const (
	cargoPreflight              = "cargo-check"
	cargoCommand                = "cargo"
	cargoManifest               = "Cargo.toml"
	cargoCheckArgument          = "check"
	cargoQuietArgument          = "--quiet"
	preflightUnsupportedMessage = "lsp preflight %q: unsupported"
	preflightManifestMessage    = "cargo-check preflight: stat Cargo.toml: %w"
	preflightMissingMessage     = "cargo-check preflight: cargo not found: %w"
	preflightFailureMessage     = "cargo-check preflight: %w"
	preflightOutputMessage      = "cargo-check preflight: %w: %s"
	preflightCompletedMessage   = "preflight completed"
	preflightCleanupMessage     = "cargo-check cleanup not confirmed: %w"
	preflightTimeout            = 2 * time.Minute
)

// runPreflights executes configured startup checks in order.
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

// runPreflight dispatches a named startup check.
func (p *Provider) runPreflight(workspaceRoot, name string) error {
	switch strings.TrimSpace(name) {
	case "":
		return nil
	case cargoPreflight:
		return p.runCargoCheckPreflight(workspaceRoot)
	default:
		return fmt.Errorf(preflightUnsupportedMessage, name)
	}
}

// runCargoCheckPreflight owns cargo and its descendants until cleanup completes.
func (p *Provider) runCargoCheckPreflight(workspaceRoot string) error {
	manifest := filepath.Join(workspaceRoot, cargoManifest)
	if _, err := os.Stat(manifest); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf(preflightManifestMessage, err)
	}
	if _, err := exec.LookPath(cargoCommand); err != nil {
		return fmt.Errorf(preflightMissingMessage, err)
	}
	var entries []string
	if p != nil {
		entries = p.env
	}
	environment, err := processrunner.ParseEnvironment(entries)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(p.lifecycleContext(), preflightTimeout)
	defer cancel()
	handle, err := processrunner.Start(ctx, processrunner.Invocation{Name: cargoPreflight, Binary: cargoCommand, Args: []string{cargoCheckArgument, cargoQuietArgument}, Directory: workspaceRoot, Environment: environment}, processrunner.RunOptions{})
	if err != nil {
		return fmt.Errorf(preflightFailureMessage, err)
	}
	waitCtx, stopWait := context.WithTimeout(context.Background(), preflightTimeout+20*time.Second)
	defer stopWait()
	result, err := handle.Wait(waitCtx)
	if waitCtx.Err() != nil {
		return fmt.Errorf(preflightCleanupMessage, waitCtx.Err())
	}
	if cleanupErr := handle.CleanupError(); cleanupErr != nil {
		return errors.Join(err, fmt.Errorf(preflightCleanupMessage, cleanupErr))
	}
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
	}
	if err != nil {
		trimmed := strings.TrimSpace(string(result.Output))
		if trimmed == "" {
			return fmt.Errorf(preflightFailureMessage, err)
		}
		return fmt.Errorf(preflightOutputMessage, err, trimmed)
	}
	if p != nil && p.logger != nil {
		p.logger.Debug(preflightCompletedMessage, slog.String("name", cargoPreflight), slog.String("workspace_root", workspaceRoot))
	}
	return nil
}
