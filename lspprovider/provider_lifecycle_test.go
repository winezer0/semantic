package lspprovider

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/processkit/processrunner"
	"github.com/winezer0/semantic/semtypes"
)

// TestProviderExternalHealth keeps the externally owned server alive across probes.
func TestProviderExternalHealth(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	if output, err := exec.Command("go", "build", "-o", binary, "../../vulndemo/others/process-lifecycle/main.go").CombinedOutput(); err != nil {
		t.Fatalf("fixture build: %v: %s", err, output)
	}
	directory := t.TempDir()
	handle, err := processrunner.Start(t.Context(), processrunner.Invocation{Binary: binary, Args: []string{"-mode", "tcp-lsp", "-directory", directory}}, processrunner.RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		handle.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := handle.Wait(ctx); err != nil && ctx.Err() != nil {
			t.Fatal(err)
		}
		if err := handle.CleanupError(); err != nil {
			t.Fatal(err)
		}
	})
	var address []byte
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		address, err = os.ReadFile(filepath.Join(directory, "address"))
		if err == nil && len(address) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(address) == 0 {
		t.Fatalf("server did not publish address: %v", err)
	}
	p := NewProviderFromConfig(&semtypes.LSPProviderConfig{ProviderConfigEntry: semtypes.ProviderConfigEntry{Enabled: true}, Command: "nonexistent-local-service", Connect: &semtypes.ConnectConfig{Network: "tcp", Address: string(address)}}, nil)
	if !p.Available() {
		t.Fatal("external attachment must not require a local executable")
	}
	for index := 0; index < 2; index++ {
		if err := p.HealthCheck(directory); err != nil {
			t.Fatal(err)
		}
		select {
		case <-handle.Done():
			t.Fatal("external service was stopped by health check")
		default:
		}
	}
	p.initTimeout = 0
	if err := p.EnsureClient(directory); err != nil {
		t.Fatal(err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-handle.Done():
		t.Fatal("provider close terminated external server")
	default:
	}
	p.connect.Network = "invalid-network"
	if p.Available() || p.HealthCheck(directory) == nil {
		t.Fatal("invalid external configuration accepted")
	}
}

// TestProviderOwnedStartup covers local initialization, failure cleanup and managed preflights.
func TestProviderOwnedStartup(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	if output, err := exec.Command("go", "build", "-o", binary, "../../vulndemo/others/process-lifecycle/main.go").CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v: %s", err, output)
	}
	for _, behavior := range []string{"normal", "fail-initialize"} {
		t.Run(behavior, func(t *testing.T) {
			p := NewProvider(binary, []string{"-behavior", behavior}, []string{"go"}, 1, nil)
			p.initTimeout = 0
			p.connectOnce = nil
			err := p.EnsureClient(t.TempDir())
			if behavior == "normal" {
				if err != nil {
					t.Fatal(err)
				}
				if err := p.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err == nil || p.client != nil {
					t.Fatalf("failed initialization published client: %v", err)
				}
			}
		})
	}
	t.Run("fallback spawn", func(t *testing.T) {
		p := NewProvider(binary, nil, []string{"go"}, 1, nil)
		p.connect = &semtypes.ConnectConfig{Network: "tcp", Address: "127.0.0.1:0", FallbackSpawn: true}
		if err := p.EnsureClient(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("command and dependencies", func(t *testing.T) {
		p := NewProvider(binary, nil, []string{"go"}, 1, nil)
		p.env = []string{"PROCESS_LIFECYCLE_MODE=output"}
		p.healthChecks = []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"-mode", "output"}, ExpectOutput: "fixture healthy"}}}
		p.spec = &semtypes.LSPProviderConfig{DependsOn: []semtypes.CMDHealthCheckSpec{{Command: binary, Args: []string{"-mode", "output"}, ExpectOutput: "fixture healthy"}}}
		if err := p.HealthCheck(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		p.spec.DependsOn[0].ExpectOutput = "missing"
		if err := p.HealthCheck(t.TempDir()); err == nil || !strings.Contains(err.Error(), "dependency") {
			t.Fatalf("dependency failure: %v", err)
		}
	})
	t.Run("preflight", func(t *testing.T) {
		dir := t.TempDir()
		name := "cargo"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		data, err := os.ReadFile(binary)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		p := NewProvider(binary, nil, nil, 1, nil)
		p.spec = &semtypes.LSPProviderConfig{Preflights: []string{"", cargoPreflight}}
		if err := p.runPreflights(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, cargoManifest), []byte("[package]"), 0600); err != nil {
			t.Fatal(err)
		}
		p.env = []string{"PROCESS_LIFECYCLE_MODE=output"}
		if err := p.runPreflights(dir); err != nil {
			t.Fatal(err)
		}
		p.env = []string{"PROCESS_LIFECYCLE_MODE=failed"}
		if err := p.runPreflights(dir); err == nil || !strings.Contains(err.Error(), "fixture failed") {
			t.Fatalf("preflight failure: %v", err)
		}
		p.spec.Preflights = []string{"unknown"}
		if err := p.runPreflights(dir); err == nil {
			t.Fatal("unknown preflight accepted")
		}
	})
	p := NewProvider("", nil, nil, 1, nil)
	if _, err := p.dialOrSpawn(t.TempDir()); err == nil {
		t.Fatal("empty command accepted")
	}
	p.connect = &semtypes.ConnectConfig{Network: "invalid", Address: "fixture"}
	if _, err := p.dialOrSpawn(t.TempDir()); err == nil {
		t.Fatal("invalid attach accepted")
	}
}
