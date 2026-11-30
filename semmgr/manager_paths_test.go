package semmgr

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

type behaviorProvider struct {
	mockProvider
	supplemental      bool
	fileResult        *semtypes.EnrichResult
	fileErr, closeErr error
}

// Supplemental declares participation in the supplementary provider layer.
func (p *behaviorProvider) Supplemental() bool { return p.supplemental }

// EnrichFile returns a controlled incremental result.
func (p *behaviorProvider) EnrichFile(context.Context, memstore.ContextStore, string, string) (*semtypes.EnrichResult, error) {
	return p.fileResult, p.fileErr
}

// Close verifies manager error aggregation without launching a process.
func (p *behaviorProvider) Close() error { p.closed = true; return p.closeErr }

type scopedProvider struct{ *behaviorProvider }

// EnrichRepo verifies that repository-aware providers receive their root and prefix.
func (p *scopedProvider) EnrichRepo(_ context.Context, _ memstore.ContextStore, prefix, root string) (*semtypes.EnrichResult, error) {
	return &semtypes.EnrichResult{Provider: prefix, Language: root}, nil
}

type failingStore struct{ memstore.ContextStore }

// AllNodesContext reports a graph read failure without partial language evidence.
func (failingStore) AllNodesContext(context.Context) ([]*basetypes.Node, error) {
	return nil, errors.New("fixture graph read failure")
}

// TestManagerConfigurationDiscovery verifies registration and selection remain process-free.
func TestManagerConfigurationDiscovery(t *testing.T) {
	cfg := DefaultConfig()
	m := NewManager(cfg, nil)
	m.RegisterBuiltinProviders()
	if !m.Enabled() || !m.Config().Enabled || len(m.AllProviders()) == 0 {
		t.Fatal("default providers missing")
	}
	if m.GoAnalysisProvider() == nil {
		t.Fatal("Go provider missing")
	}
	for _, status := range m.Stats() {
		if status.Status != semtypes.ProviderUnchecked && status.Status != semtypes.ProviderUnavailable {
			t.Fatalf("registration checked provider: %+v", status)
		}
	}
	m.DisableLSP()
	for _, entry := range m.Config().LSP {
		if entry.Enabled {
			t.Fatal("LSP was not disabled")
		}
	}
	if m.ProviderForLanguage("not-a-language") != nil {
		t.Fatal("unexpected language selection")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	empty := NewManager(semtypes.Config{}, nil)
	if empty.Enabled() || empty.HasProviders() || empty.GoAnalysisProvider() != nil || empty.LSPProvider() != nil || empty.ProviderForLanguage("go") != nil || empty.BuildLSPHelper(t.TempDir(), "repo") != nil {
		t.Fatal("empty manager acquired a provider")
	}
}

// TestManagerConfigOverrides verifies enabled and priority rules across provider domains.
func TestManagerConfigOverrides(t *testing.T) {
	entry := func(name string, priority int, enabled bool) semtypes.ProviderConfigEntry {
		return semtypes.ProviderConfigEntry{Name: name, Priority: priority, Enabled: enabled}
	}
	cfg := semtypes.Config{Enabled: true,
		TSTypes:    []semtypes.TSTypesProviderConfig{{ProviderConfigEntry: entry("trees", 1, true)}},
		GoAnalysis: []semtypes.GoAnalysisProviderConfig{{ProviderConfigEntry: entry("go", 2, true)}},
		SCIP:       []semtypes.SCIPProviderConfig{{ProviderConfigEntry: entry("scip", 3, true)}},
		LSP:        []semtypes.LSPProviderConfig{{ProviderConfigEntry: entry("lsp", 4, true)}, {ProviderConfigEntry: entry("disabled", 5, false)}},
	}
	m := NewManager(cfg, nil)
	for index, name := range []string{"trees", "go", "scip", "lsp"} {
		priority, ok := m.configPriorityFor(name)
		if !ok || priority != index+1 || m.providerDisabled(name) {
			t.Fatalf("override %s = %d,%v", name, priority, ok)
		}
	}
	if !m.providerDisabled("disabled") || m.providerDisabled("unknown") {
		t.Fatal("disabled provider rules incorrect")
	}
	if _, ok := m.configPriorityFor("unknown"); ok {
		t.Fatal("invented unknown priority")
	}
	if _, ok := m.configPriorityFor("disabled"); ok {
		t.Fatal("disabled priority selected")
	}
	m.RegisterProvider(&mockProvider{name: "disabled", languages: []string{"go"}, available: true})
	if len(m.selectProviders()) != 0 {
		t.Fatal("disabled provider selected")
	}
}

// TestManagerIncrementalAndSupplemental verifies the same health gate covers each entry path.
func TestManagerIncrementalAndSupplemental(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	node := &basetypes.Node{ID: "main", Language: "go", FilePath: file}
	g := memstore.New()
	g.AddNode(node)
	primary := &behaviorProvider{mockProvider: mockProvider{name: "primary", languages: []string{"go"}, available: true}, fileResult: &semtypes.EnrichResult{Provider: "primary"}}
	extra := &behaviorProvider{mockProvider: mockProvider{name: "extra", languages: []string{"other", "go"}, available: true}, supplemental: true, fileResult: &semtypes.EnrichResult{Provider: "extra"}}
	m := NewManager(semtypes.Config{Enabled: true}, nil)
	m.RegisterProvider(primary)
	m.RegisterProvider(extra)
	result, err := m.EnrichFile(t.Context(), g, root, file)
	if err != nil || result == nil || result.Provider != "primary" {
		t.Fatalf("incremental result=%+v err=%v", result, err)
	}
	primary.fileResult = nil
	result, err = m.EnrichFile(t.Context(), g, root, file)
	if err != nil || result == nil || result.Provider != "extra" {
		t.Fatalf("supplemental result=%+v err=%v", result, err)
	}
	extra.fileErr = errors.New("fixture incremental failure")
	if _, err := m.EnrichFile(t.Context(), g, root, file); err != nil {
		t.Fatal(err)
	}
	if result, err := m.EnrichFile(t.Context(), g, root, filepath.Join(root, "absent.go")); err != nil || result != nil {
		t.Fatalf("empty file result=%+v err=%v", result, err)
	}
	results, err := m.EnrichAllWithData(t.Context(), []*basetypes.Node{node}, nil, map[string]string{"repo": root})
	if err != nil || len(results) != 2 {
		t.Fatalf("full results=%+v err=%v", results, err)
	}
	if len(m.Stats()) != 3 || m.Stats()[0].LastResult == nil {
		t.Fatal("last results not published")
	}
	primary.closeErr = errors.New("fixture close failure")
	if err := m.Close(); err == nil || !extra.closed {
		t.Fatal("close did not aggregate failure and finish other providers")
	}
	disabled := NewManager(semtypes.Config{}, nil)
	if result, err := disabled.EnrichFile(t.Context(), g, root, file); err != nil || result != nil {
		t.Fatal("disabled incremental provider ran")
	}
}

// TestManagerScopedAndFailurePaths verifies language evidence precedes health and enrichment.
func TestManagerScopedAndFailurePaths(t *testing.T) {
	root := t.TempDir()
	g := memstore.New()
	g.AddNode(&basetypes.Node{ID: "go", Language: "go", FilePath: "main.go"})
	p := &scopedProvider{&behaviorProvider{mockProvider: mockProvider{name: "scoped", languages: []string{"go"}, available: true}}}
	m := NewManager(semtypes.Config{Enabled: true}, nil)
	m.RegisterProvider(p)
	results, err := m.EnrichAll(t.Context(), g, map[string]string{"prefix": root})
	if err != nil || len(results) != 1 || results[0].Provider != "prefix" || results[0].Language != root {
		t.Fatalf("scoped result=%+v err=%v", results, err)
	}
	if _, err := m.EnrichAll(t.Context(), failingStore{g}, map[string]string{"prefix": root}); err == nil {
		t.Fatal("graph read failure ignored")
	}
	failure := &probeProvider{mockProvider: mockProvider{name: "failure", languages: []string{"go"}, available: true}, failure: errors.New("fixture probe failure")}
	failed := NewManager(semtypes.Config{Enabled: true}, nil)
	failed.RegisterProvider(failure)
	if _, err := failed.EnrichAll(t.Context(), g, map[string]string{"repo": root}); !errors.Is(err, failure.failure) {
		t.Fatal(err)
	}
	if failed.Stats()[0].Status != semtypes.ProviderFailed || !failed.HasProviders() {
		t.Fatal("failed probe cannot retry or has no error status")
	}
	broken := &mockProvider{name: "broken", languages: []string{"go"}, available: true, enrichFunc: func(memstore.ContextStore, string) (*semtypes.EnrichResult, error) {
		return nil, errors.New("fixture enrichment failure")
	}}
	failing := NewManager(semtypes.Config{Enabled: true}, nil)
	failing.RegisterProvider(broken)
	if _, err := failing.EnrichAll(t.Context(), g, map[string]string{"repo": root}); err == nil {
		t.Fatal("enrichment failure ignored")
	}
}
