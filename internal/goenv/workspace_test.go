package goenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestForRoot verifies environment isolation without changing the host process.
func TestForRoot(t *testing.T) {
	for _, name := range []string{"module", "workspace", "plain"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if name != "plain" {
				require.NoError(t, os.WriteFile(filepath.Join(root, moduleFile), []byte("module example.test/local\n"), 0600))
			}
			if name == "workspace" {
				require.NoError(t, os.WriteFile(filepath.Join(root, workspaceFile), []byte("go 1.26\nuse .\n"), 0600))
			}
			input := []string{"PATH=keep", "GOWORK=host", "gowork=duplicate"}
			before := append([]string(nil), input...)
			got := ForRoot(root, input)
			switch name {
			case "module":
				require.Equal(t, []string{"PATH=keep", "GOWORK=off"}, got)
			case "workspace":
				require.Equal(t, []string{"PATH=keep", "GOWORK=" + filepath.Join(root, workspaceFile)}, got)
			default:
				require.Equal(t, input, got)
			}
			require.Equal(t, before, input)
		})
	}
}
