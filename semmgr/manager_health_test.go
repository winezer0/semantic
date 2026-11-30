package semmgr

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

type probeProvider struct {
	mockProvider
	calls    atomic.Int64
	identity string
	failure  error
	gate     <-chan struct{}
}

// HealthIdentity supplies a representative effective command and argument identity.
func (p *probeProvider) HealthIdentity() any { return p.identity }

// HealthCheck counts owned probes and optionally waits for controlled completion.
func (p *probeProvider) HealthCheck(string) error {
	p.calls.Add(1)
	if p.gate != nil {
		<-p.gate
	}
	return p.failure
}

// TestHealthCache verifies coalescing, invalidation, environment and workspace keys.
func TestHealthCache(t *testing.T) {
	p := &probeProvider{mockProvider: mockProvider{name: "probe", languages: []string{"go"}, available: true}, identity: "command args env"}
	m := NewManager(semtypes.Config{Enabled: true}, nil)
	m.RegisterProvider(p)
	if p.calls.Load() != 0 {
		t.Fatal("registration performed a deep probe")
	}
	root := t.TempDir()
	gate := make(chan struct{})
	p.gate = gate
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			if err := m.checkProvider(context.Background(), p, root); err != nil {
				t.Error(err)
			}
		})
	}
	deadline := time.Now().Add(time.Second)
	for p.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(gate)
	group.Wait()
	if got := p.calls.Load(); got != 1 {
		t.Fatalf("concurrent probes=%d, want 1", got)
	}
	p.gate = nil
	if err := m.checkProvider(context.Background(), p, root); err != nil {
		t.Fatal(err)
	}
	if p.calls.Load() != 1 {
		t.Fatal("successful probe was not cached")
	}
	for _, change := range []struct {
		name  string
		apply func()
	}{
		{"arguments", func() { p.identity = "command changed-args env" }},
		{"environment", func() { t.Setenv("SEMANTIC_PROBE_CACHE_TEST", "changed") }},
		{"workspace", func() { root = t.TempDir() }},
		{"configuration", func() { m.config.TimeoutSeconds++ }},
		{"explicit invalidation", m.InvalidateHealth},
	} {
		t.Run(change.name, func(t *testing.T) {
			before := p.calls.Load()
			change.apply()
			if err := m.checkProvider(context.Background(), p, root); err != nil {
				t.Fatal(err)
			}
			if p.calls.Load() != before+1 {
				t.Fatal("changed conditions did not recheck")
			}
		})
	}
	m.InvalidateHealth()
	p.failure = errors.New("retryable failure")
	if err := m.checkProvider(context.Background(), p, root); !errors.Is(err, p.failure) {
		t.Fatal(err)
	}
	before := p.calls.Load()
	if err := m.checkProvider(context.Background(), p, root); !errors.Is(err, p.failure) {
		t.Fatal(err)
	}
	if p.calls.Load() != before {
		t.Fatal("failure backoff was ignored")
	}
	time.Sleep(healthFailureTTL + 10*time.Millisecond)
	p.failure = nil
	if err := m.checkProvider(context.Background(), p, root); err != nil {
		t.Fatal(err)
	}
	if p.calls.Load() != before+1 {
		t.Fatal("failed probe could not retry")
	}
}

// TestTaskLanguageProbe verifies that Go tasks never check unrelated C# providers.
func TestTaskLanguageProbe(t *testing.T) {
	m := NewManager(semtypes.Config{Enabled: true}, nil)
	goProvider := &probeProvider{mockProvider: mockProvider{name: "go", languages: []string{"go"}, available: true}}
	csharp := &probeProvider{mockProvider: mockProvider{name: "omnisharp", languages: []string{"csharp"}, available: true}}
	m.RegisterProvider(goProvider)
	m.RegisterProvider(csharp)
	g := memstore.New()
	g.AddNode(&basetypes.Node{ID: "go-main", Language: "go", FilePath: "main.go"})
	results, err := m.EnrichAll(context.Background(), g, map[string]string{"project": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Provider != "go" {
		t.Fatalf("results=%+v", results)
	}
	if goProvider.calls.Load() != 1 || csharp.calls.Load() != 0 {
		t.Fatalf("go checks=%d C# checks=%d", goProvider.calls.Load(), csharp.calls.Load())
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
}
