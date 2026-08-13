package tstypes

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
)

// TestDefaultConfigs_ExcludesGo verifies that Go is owned by the compiler-level provider.
func TestDefaultConfigs_ExcludesGo(t *testing.T) {
	t.Parallel()

	configs := DefaultConfigs()
	for _, config := range configs {
		require.NotEqual(t, "go-typecheck", config.Name)
		for _, language := range config.Languages {
			require.NotEqual(t, basetypes.LanguageGo, language)
		}
	}
}
