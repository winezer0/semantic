package lspprovider

import (
	"path/filepath"
	"strings"

	"github.com/winezer0/semantic/semtypes"
)

var extToSpec map[string]*semtypes.LSPProviderConfig
var nameToSpec map[string]*semtypes.LSPProviderConfig

// RefreshSpecIndexes 根据配置重建扩展名与名称索引。
func RefreshSpecIndexes(specs []semtypes.LSPProviderConfig) {
	extToSpec = make(map[string]*semtypes.LSPProviderConfig, 64)
	nameToSpec = make(map[string]*semtypes.LSPProviderConfig, len(specs))
	for i := range specs {
		spec := &specs[i]
		nameToSpec[spec.Name] = spec
		for _, ext := range spec.Extensions {
			lower := strings.ToLower(ext)
			if current, ok := extToSpec[lower]; !ok || spec.Priority < current.Priority {
				extToSpec[lower] = spec
			}
		}
	}
}

// SpecForExtension 返回扩展名对应的优先服务配置。
func SpecForExtension(ext string) *semtypes.LSPProviderConfig {
	if ext == "" {
		return nil
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return extToSpec[strings.ToLower(ext)]
}

// SpecForPath 返回文件路径对应的服务配置。
func SpecForPath(path string) *semtypes.LSPProviderConfig {
	return SpecForExtension(filepath.Ext(path))
}

// SpecByName 返回指定名称的服务配置。
func SpecByName(name string) *semtypes.LSPProviderConfig {
	return nameToSpec[name]
}

// LanguageIDForPath 返回路径对应的 LSP languageId。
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
