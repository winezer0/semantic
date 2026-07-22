package lspresolver

import (
	"path/filepath"
	"strings"
	"sync"

	"github.com/winezer0/semantic/semtypes"
)

// ResolverHelperRegistry is an LSPHelper registry for multi-repository scenarios.
type ResolverHelperRegistry struct {
	mu      sync.RWMutex
	entries []registryEntry
}

type registryEntry struct {
	prefix string
	helper semtypes.LSPHelper
}

// NewResolverHelperRegistry creates an empty registry.
func NewResolverHelperRegistry() *ResolverHelperRegistry {
	return &ResolverHelperRegistry{}
}

// Register registers a helper for the specified repository prefix.
func (r *ResolverHelperRegistry) Register(repoPrefix string, helper semtypes.LSPHelper) {
	r.mu.Lock()
	defer r.mu.Unlock()
	repoPrefix = strings.Trim(repoPrefix, "/")
	kept := r.entries[:0]
	for _, entry := range r.entries {
		if entry.prefix != repoPrefix {
			kept = append(kept, entry)
		}
	}
	r.entries = kept
	if helper != nil {
		r.entries = append(r.entries, registryEntry{prefix: repoPrefix, helper: helper})
	}
	for index := 1; index < len(r.entries); index++ {
		for current := index; current > 0 && len(r.entries[current].prefix) > len(r.entries[current-1].prefix); current-- {
			r.entries[current], r.entries[current-1] = r.entries[current-1], r.entries[current]
		}
	}
}

// Unregister removes the helper for the specified repository prefix.
func (r *ResolverHelperRegistry) Unregister(repoPrefix string) {
	r.Register(repoPrefix, nil)
}

// Helpers returns a snapshot of all currently registered helpers.
func (r *ResolverHelperRegistry) Helpers() []semtypes.LSPHelper {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]semtypes.LSPHelper, 0, len(r.entries))
	for _, entry := range r.entries {
		out = append(out, entry.helper)
	}
	return out
}

// Close closes all registered helpers.
func (r *ResolverHelperRegistry) Close() error {
	r.mu.Lock()
	entries := r.entries
	r.entries = nil
	r.mu.Unlock()
	for _, entry := range entries {
		if closer, ok := entry.helper.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
	}
	return nil
}

// SupportsPath reports whether a matching helper exists for the given path.
func (r *ResolverHelperRegistry) SupportsPath(relPath string) bool {
	helper, _ := r.helperFor(relPath)
	if helper == nil {
		return false
	}
	stripped, _ := r.stripPrefix(relPath)
	return helper.SupportsPath(stripped)
}

// Definition looks up the definition location in the specified path.
func (r *ResolverHelperRegistry) Definition(relPath string, oneBasedLine int, name string) (string, int, bool) {
	helper, prefix := r.helperFor(relPath)
	if helper == nil {
		return "", 0, false
	}
	stripped, _ := r.stripPrefix(relPath)
	defRel, defLine, ok := helper.Definition(stripped, oneBasedLine, name)
	if !ok {
		return "", 0, false
	}
	if prefix == "" {
		return defRel, defLine, true
	}
	return prefix + "/" + defRel, defLine, true
}

// helperFor returns the helper best matching the given path.
func (r *ResolverHelperRegistry) helperFor(relPath string) (semtypes.LSPHelper, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	normalized := filepath.ToSlash(relPath)
	for _, entry := range r.entries {
		if entry.prefix == "" {
			continue
		}
		if normalized == entry.prefix || strings.HasPrefix(normalized, entry.prefix+"/") {
			return entry.helper, entry.prefix
		}
	}
	for _, entry := range r.entries {
		if entry.prefix == "" {
			return entry.helper, ""
		}
	}
	return nil, ""
}

// stripPrefix strips the matching repository prefix from the path.
func (r *ResolverHelperRegistry) stripPrefix(relPath string) (string, string) {
	_, prefix := r.helperFor(relPath)
	if prefix == "" {
		return relPath, ""
	}
	normalized := filepath.ToSlash(relPath)
	stripped := strings.TrimPrefix(normalized, prefix+"/")
	if stripped == normalized {
		stripped = ""
	}
	return stripped, prefix
}
