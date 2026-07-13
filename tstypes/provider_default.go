package tstypes

import (
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes/lang/csharp"
	"github.com/winezer0/semantic/tstypes/lang/dart"
	"github.com/winezer0/semantic/tstypes/lang/golang"
	"github.com/winezer0/semantic/tstypes/lang/java"
	"github.com/winezer0/semantic/tstypes/lang/kotlin"
	"github.com/winezer0/semantic/tstypes/lang/php"
	"github.com/winezer0/semantic/tstypes/lang/python"
	"github.com/winezer0/semantic/tstypes/lang/ruby"
	"github.com/winezer0/semantic/tstypes/lang/rust"
	"github.com/winezer0/semantic/tstypes/lang/swift"
	"github.com/winezer0/semantic/tstypes/lang/typescript"
	"github.com/winezer0/semantic/tstypes/langspec"
	"go.uber.org/zap"
)

// nameToSpec 将配置中的服务名称映射到对应的LangSpec实例。
// 每新增一种语言支持，在此表和 DefaultConfigs 中各加一条记录。
var nameToSpec = map[string]*langspec.LangSpec{
	"java-types":       java.JavaSpec(),
	"python-types":     python.PythonSpec(),
	"ruby-types":       ruby.RubySpec(),
	"rust-types":       rust.RustSpec(),
	"swift-types":      swift.SwiftSpec(),
	"typescript-types": typescript.TypeScriptSpec(),
	"csharp-types":     csharp.CSharpSpec(),
	"dart-types":       dart.DartSpec(),
	"go-types":         golang.GoSpec(),
	"kotlin-types":     kotlin.KotlinSpec(),
	"php-types":        php.PhpSpec(),
}

// NewProviderFromConfig 根据配置项创建进程内类型解析Provider。
// 若配置 disabled 或名称无对应 LangSpec，返回 nil。
func NewProviderFromConfig(cfg *semtypes.TSTypesProviderConfig, logger *zap.Logger) *Provider {
	if !cfg.Enabled {
		return nil
	}
	spec := nameToSpec[cfg.Name]
	if spec == nil {
		return nil
	}
	if logger == nil {
		logger = zap.NewNop()
	}
	return &Provider{spec: spec, logger: logger}
}

// DefaultProviders 构造全部支持语言的进程内类型解析Provider列表，服务启动时自动注册
// 可通过配置项 semantic.providers 下对应名称的 enabled:false 关闭指定语言解析器
func DefaultProviders(logger *zap.Logger) []*Provider {
	return []*Provider{
		NewProvider(java.JavaSpec(), logger),
		NewProvider(python.PythonSpec(), logger),
		NewProvider(ruby.RubySpec(), logger),
		NewProvider(rust.RustSpec(), logger),
		NewProvider(swift.SwiftSpec(), logger),
		NewProvider(typescript.TypeScriptSpec(), logger),
		NewProvider(csharp.CSharpSpec(), logger),
		NewProvider(dart.DartSpec(), logger),
		NewProvider(golang.GoSpec(), logger),
		NewProvider(kotlin.KotlinSpec(), logger),
		NewProvider(php.PhpSpec(), logger),
	}
}

// DefaultConfigs 返回进程内类型解析 Provider 的默认配置条目列表。
// 每个条目对应一种语言，调用方可通过 enabled:false 关闭指定语言的解析器。
// Go 语言由 goanalysis 包提供编译器级 Provider，不在此列表中。
func DefaultConfigs() []semtypes.TSTypesProviderConfig {
	return []semtypes.TSTypesProviderConfig{
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "java-types", Priority: 1, Enabled: true}, Languages: []string{"java"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "python-types", Priority: 1, Enabled: true}, Languages: []string{"python"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "ruby-types", Priority: 1, Enabled: true}, Languages: []string{"ruby"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "rust-types", Priority: 1, Enabled: true}, Languages: []string{"rust"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "swift-types", Priority: 1, Enabled: true}, Languages: []string{"swift"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "typescript-types", Priority: 1, Enabled: true}, Languages: []string{"typescript", "javascript"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "csharp-types", Priority: 1, Enabled: true}, Languages: []string{"csharp"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "dart-types", Priority: 1, Enabled: true}, Languages: []string{"dart"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "go-types", Priority: 1, Enabled: true}, Languages: []string{"go"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "kotlin-types", Priority: 1, Enabled: true}, Languages: []string{"kotlin"}},
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "php-types", Priority: 1, Enabled: true}, Languages: []string{"php"}},
	}
}
