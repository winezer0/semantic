// Package goenv isolates Go tools from unrelated host workspaces.
package goenv

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// WorkspaceKey selects the workspace used by Go tools.
	WorkspaceKey      = "GOWORK"
	workspaceFile     = "go.work"
	moduleFile        = "go.mod"
	workspaceDisabled = "off"
)

// ForRoot replaces inherited workspace selection for a module or workspace root.
// Callers must handle explicit user overrides before calling this function.
func ForRoot(root string, env []string) []string {
	value := ""
	if regularFile(filepath.Join(root, workspaceFile)) {
		absolute, err := filepath.Abs(filepath.Join(root, workspaceFile))
		if err != nil {
			return append([]string(nil), env...)
		}
		value = absolute
	} else if regularFile(filepath.Join(root, moduleFile)) {
		value = workspaceDisabled
	}
	if value == "" {
		return append([]string(nil), env...)
	}
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, WorkspaceKey) {
			out = append(out, entry)
		}
	}
	return append(out, WorkspaceKey+"="+value)
}

// regularFile reports whether the path is an existing regular file.
func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
