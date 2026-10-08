package lspprovider

import (
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/winezer0/semantic/semtypes"
)

type specIndexes struct {
	byExtension map[string]*semtypes.LSPProviderConfig
	byName      map[string]*semtypes.LSPProviderConfig
}

var currentSpecIndexes atomic.Pointer[specIndexes]

// RefreshSpecIndexes publishes a complete immutable extension and name index.
func RefreshSpecIndexes(specs []semtypes.LSPProviderConfig) {
	next := &specIndexes{
		byExtension: make(map[string]*semtypes.LSPProviderConfig, 64),
		byName:      make(map[string]*semtypes.LSPProviderConfig, len(specs)),
	}
	for i := range specs {
		copy := specs[i]
		spec := &copy
		next.byName[spec.Name] = spec
		for _, ext := range spec.Extensions {
			lower := strings.ToLower(ext)
			if current, ok := next.byExtension[lower]; !ok || spec.Priority < current.Priority {
				next.byExtension[lower] = spec
			}
		}
	}
	currentSpecIndexes.Store(next)
}

// SpecForExtension returns the preferred server configuration for an extension.
func SpecForExtension(ext string) *semtypes.LSPProviderConfig {
	if ext == "" {
		return nil
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	current := currentSpecIndexes.Load()
	if current == nil {
		return nil
	}
	return current.byExtension[strings.ToLower(ext)]
}

// SpecForPath returns the server configuration for a file path.
func SpecForPath(path string) *semtypes.LSPProviderConfig {
	return SpecForExtension(filepath.Ext(path))
}

// SpecByName returns the server configuration with the given name.
func SpecByName(name string) *semtypes.LSPProviderConfig {
	current := currentSpecIndexes.Load()
	if current == nil {
		return nil
	}
	return current.byName[name]
}

// LanguageIDForPath returns the configured language ID for a file path.
func LanguageIDForPath(path string) string {
	spec := SpecForPath(path)
	if spec == nil {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(path))
	if id, ok := spec.LanguageIDs[ext]; ok {
		return id
	}
	if len(spec.Languages) > 0 {
		return spec.Languages[0]
	}
	return ""
}
