package scip

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// TestIndexerManagedLifecycle exercises the real command adapter and caller cancellation.
func TestIndexerManagedLifecycle(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	if body, err := exec.Command("go", "build", "-o", binary, "../../vulndemo/others/process-lifecycle/main.go").CombinedOutput(); err != nil {
		t.Fatalf("fixture build: %v: %s", err, body)
	}
	for _, test := range []struct {
		name, mode string
		canceled   bool
	}{
		{"success", "scip", false}, {"failure", "failed", false}, {"pre-canceled", "scip", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if test.canceled {
				cancel()
			}
			p := &Provider{command: binary, args: []string{"-mode", test.mode}, timeout: time.Second}
			path, err := p.runIndexer(ctx, t.TempDir())
			if test.canceled {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				return
			}
			if test.mode == "failed" {
				if err == nil || !strings.Contains(err.Error(), "fixture failed") {
					t.Fatalf("lost output: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(filepath.Dir(path))
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "fixture index" {
				t.Fatalf("index=%q err=%v", data, err)
			}
		})
	}
	for _, mode := range []string{"scip-empty", "scip", "failed"} {
		t.Run("enrich "+mode, func(t *testing.T) {
			p := NewProvider(binary, []string{"-mode", mode}, []string{"go"}, 1, nil)
			if !p.Available() {
				t.Fatal("fixture unavailable")
			}
			p.healthCheck = []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"-mode", "output"}, ExpectOutput: "fixture healthy"}}}
			if err := p.HealthCheck(""); err != nil {
				t.Fatal(err)
			}
			result, err := p.Enrich(t.Context(), memstore.New(), t.TempDir())
			if mode == "scip-empty" {
				if err != nil || result.Provider != "scip-go" || result.Language != "go" {
					t.Fatalf("result=%+v err=%v", result, err)
				}
			} else if err == nil {
				t.Fatal("invalid index succeeded")
			}
		})
	}
	t.Run("deadline", func(t *testing.T) {
		p := &Provider{command: binary, args: []string{"-mode", "wait"}, timeout: 50 * time.Millisecond}
		_, err := p.runIndexer(t.Context(), t.TempDir())
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("deadline=%v", err)
		}
	})
	t.Run("cancel running tree", func(t *testing.T) {
		directory := t.TempDir()
		p := &Provider{command: binary, args: []string{"-mode", "launcher", "-directory", directory}, timeout: time.Minute}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := p.runIndexer(ctx, directory); done <- err }()
		heartbeat := filepath.Join(directory, "heartbeat")
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(heartbeat); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("descendant did not start")
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel=%v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("cleanup did not return")
		}
		before, err := os.ReadFile(heartbeat)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		after, err := os.ReadFile(heartbeat)
		if err != nil || string(before) != string(after) {
			t.Fatalf("descendant survived: %v", err)
		}
	})
}
