package semmgr

import (
	"context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"log/slog"
	"testing"
)

// mockProvider is a test provider that records calls.
type mockProvider struct {
	name       string
	languages  []string
	available  bool
	enrichFunc func(g memstore.ContextStore, root string) (*semtypes.EnrichResult, error)
	closed     bool
}

func (m *mockProvider) Name() string                     { return m.name }
func (m *mockProvider) Languages() []string              { return m.languages }
func (m *mockProvider) Available() bool                  { return m.available }
func (m *mockProvider) HealthCheck(absRoot string) error { return nil }
func (m *mockProvider) Close() error                     { m.closed = true; return nil }
func (m *mockProvider) Enrich(_ context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	if m.enrichFunc != nil {
		return m.enrichFunc(g, repoRoot)
	}
	return &semtypes.EnrichResult{
		Provider:        m.name,
		Language:        m.languages[0],
		EdgesConfirmed:  5,
		EdgesAdded:      2,
		CoveragePercent: 95.0,
	}, nil
}
func (m *mockProvider) EnrichFile(_ context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	return nil, nil
}
func TestManager_EnrichAll(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "test-go", Priority: 1, Enabled: true}, Languages: []string{"go"}},
		},
	}
	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockProvider{
		name:      "test-go",
		languages: []string{"go"},
		available: true,
	})
	g := memstore.New()
	g.AddNode(&basetypes.Node{ID: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "main", FilePath: "main.go", Language: "go", IsResolved: true}.ToNodeID(), Kind: basetypes.KindFunction, Name: "main", FilePath: "main.go", Language: "go"})
	roots := map[string]string{"default": "/tmp/test"}
	results, err := mgr.EnrichAll(context.Background(), g, roots)
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, "test-go", results[0].Provider)
	assert.Equal(t, 5, results[0].EdgesConfirmed)
}
func TestManager_PrioritySelection(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "high-priority", Priority: 1, Enabled: true}, Languages: []string{"go"}},
			{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "low-priority", Priority: 2, Enabled: true}, Languages: []string{"go"}},
		},
	}
	mgr := NewManager(cfg, logger)
	highCalled := false
	lowCalled := false
	mgr.RegisterProvider(&mockProvider{
		name:      "high-priority",
		languages: []string{"go"},
		available: true,
		enrichFunc: func(g memstore.ContextStore, root string) (*semtypes.EnrichResult, error) {
			highCalled = true
			return &semtypes.EnrichResult{Provider: "high-priority", Language: "go"}, nil
		},
	})
	mgr.RegisterProvider(&mockProvider{
		name:      "low-priority",
		languages: []string{"go"},
		available: true,
		enrichFunc: func(g memstore.ContextStore, root string) (*semtypes.EnrichResult, error) {
			lowCalled = true
			return &semtypes.EnrichResult{Provider: "low-priority", Language: "go"}, nil
		},
	})
	g := memstore.New()
	roots := map[string]string{"default": "/tmp/test"}
	g.AddNode(&basetypes.Node{ID: "priority-main", Language: "go", FilePath: "main.go"})
	_, err := mgr.EnrichAll(context.Background(), g, roots)
	require.NoError(t, err)
	assert.True(t, highCalled, "high-priority provider should run")
	assert.False(t, lowCalled, "low-priority provider should not run")
}
func TestManager_UnavailableProvider(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "unavailable", Priority: 1, Enabled: true}, Languages: []string{"go"}},
		},
	}
	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockProvider{
		name:      "unavailable",
		languages: []string{"go"},
		available: false,
	})
	g := memstore.New()
	roots := map[string]string{"default": "/tmp/test"}
	results, err := mgr.EnrichAll(context.Background(), g, roots)
	require.NoError(t, err)
	assert.Len(t, results, 0)
}
func TestManager_Disabled(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{Enabled: false}
	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockProvider{
		name:      "test",
		languages: []string{"go"},
		available: true,
	})
	g := memstore.New()
	roots := map[string]string{"default": "/tmp/test"}
	results, err := mgr.EnrichAll(context.Background(), g, roots)
	require.NoError(t, err)
	assert.Nil(t, results)
}
func TestManager_Close(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{Enabled: true}
	mgr := NewManager(cfg, logger)
	p := &mockProvider{name: "test", languages: []string{"go"}, available: true}
	mgr.RegisterProvider(p)
	err := mgr.Close()
	require.NoError(t, err)
	assert.True(t, p.closed)
}
func TestManager_Stats(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	cfg := semtypes.Config{
		Enabled: true,
		SCIP: []semtypes.SCIPProviderConfig{
			{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "test-go", Priority: 1, Enabled: true}, Languages: []string{"go"}},
		},
	}
	mgr := NewManager(cfg, logger)
	mgr.RegisterProvider(&mockProvider{
		name:      "test-go",
		languages: []string{"go"},
		available: true,
	})
	stats := mgr.Stats()
	require.Len(t, stats, 1)
	assert.Equal(t, "test-go", stats[0].Name)
	assert.Equal(t, "go", stats[0].Language)
	assert.Equal(t, "unchecked", stats[0].Status)
	require.NoError(t, mgr.checkProvider(context.Background(), mgr.AllProviders()[0], t.TempDir()))
	assert.Equal(t, "ready", mgr.Stats()[0].Status)
}
