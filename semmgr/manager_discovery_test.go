package semmgr

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// TestProviderSelectionUsesDiscoverableCandidates covers priority, disabling and rediscovery.
func TestProviderSelectionUsesDiscoverableCandidates(t *testing.T) {
	for _, test := range []struct {
		name                     string
		primary, backup, enabled bool
		want                     string
	}{
		{"primary installed", true, true, true, "primary"},
		{"primary missing", false, true, true, "backup"},
		{"backup disabled", false, true, false, ""},
		{"all missing", false, false, true, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := semtypes.Config{Enabled: true, LSP: []semtypes.LSPProviderConfig{
				{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "primary", Priority: 1, Enabled: true}},
				{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "backup", Priority: 2, Enabled: test.enabled}},
			}}
			mgr := NewManager(cfg, nil)
			primary := &mockProvider{name: "primary", languages: []string{"php"}, available: test.primary}
			mgr.RegisterProvider(primary)
			mgr.RegisterProvider(&mockProvider{name: "backup", languages: []string{"php"}, available: test.backup})
			t.Cleanup(func() { require.NoError(t, mgr.Close()) })
			selected := mgr.ProviderForLanguage("php")
			if test.want == "" {
				require.Nil(t, selected)
			} else {
				require.Equal(t, test.want, selected.Name())
			}
			graph := memstore.NewMemoryStore([]*basetypes.Node{{ID: "php-fixture", Language: "php", FilePath: "main.php"}}, nil)
			results, err := mgr.EnrichAll(context.Background(), graph, map[string]string{"": t.TempDir()})
			require.NoError(t, err)
			if test.want == "" {
				require.Empty(t, results)
			} else {
				require.Len(t, results, 1)
				require.Equal(t, test.want, results[0].Provider)
			}
			primary.available = true
			require.Same(t, primary, mgr.ProviderForLanguage("php"))
		})
	}
}
