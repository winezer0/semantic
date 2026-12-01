package lspprovider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProcessEnvironment preserves configured overrides and non-Go server environments.
func TestProcessEnvironment(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/local\n"), 0600))
	for _, test := range []struct {
		name, language string
		env, want      []string
	}{
		{"Go module", "go", []string{"EXTRA=keep"}, []string{"EXTRA=keep", "GOWORK=off"}},
		{"explicit workspace", "go", []string{"GOWORK=configured"}, []string{"GOWORK=configured"}},
		{"explicit auto", "go", []string{"gowork=auto"}, []string{"gowork=auto"}},
		{"other language", "rust", []string{"EXTRA=keep"}, []string{"EXTRA=keep"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := NewProvider("fixture", nil, []string{test.language}, 1, nil)
			p.env = test.env
			require.Equal(t, test.want, p.processEnvironment(root))
			require.Equal(t, test.env, p.env)
		})
	}
}
