package scip

import (
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// DefaultConfigs returns the default configuration entries for SCIP offline index providers.
// Covers official Sourcegraph SCIP indexers and community-maintained indexers for common languages.
// Callers can disable specific language SCIP indexers by setting enabled: false.
func DefaultConfigs() []semtypes.SCIPProviderConfig {
	return []semtypes.SCIPProviderConfig{
		// --- 官方 Sourcegraph 维护的索引器 ---
		// 仓库索引：https://github.com/sourcegraph?q=scip

		// Go — https://github.com/scip-code/scip-go
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-go", Priority: 2, Enabled: true},
			Command: "scip-go", Languages: []string{"go"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// TypeScript / JavaScript / Vue — https://github.com/sourcegraph/scip-typescript
		// Vue SFC 由 scip-typescript 内部处理
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-typescript", Priority: 1, Enabled: true},
			Command: "scip-typescript", Args: []string{"index", "--infer-tsconfig"},
			Languages:   []string{"typescript", "javascript"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}, ExpectOutput: `regex:\d+\.\d+\.\d+`}}}},

		// Python — https://github.com/sourcegraph/scip-python
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-python", Priority: 1, Enabled: true},
			Command: "scip-python", Languages: []string{"python"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}, UnexpectedOutput: "SyntaxError"}, OS: []string{"linux", "darwin"}}}},

		// Java / Scala / Kotlin — https://github.com/sourcegraph/scip-java
		// 基于 SemanticDB 编译器插件
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-java", Priority: 1, Enabled: true},
			Command: "scip-java", Args: []string{"index"},
			Languages:   []string{"java", "scala", "kotlin"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// C# / Visual Basic — https://github.com/sourcegraph/scip-dotnet
		// 基于 .NET Roslyn 编译器
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-dotnet", Priority: 1, Enabled: true},
			Command: "scip-dotnet", Args: []string{"index"},
			Languages:   []string{"csharp", "visualbasic"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// Ruby — https://github.com/sourcegraph/scip-ruby
		// 基于 Sorbet 类型检查器
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-ruby", Priority: 1, Enabled: false},
			Command: "scip-ruby", Languages: []string{"ruby"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// C / C++ — https://github.com/sourcegraph/scip-clang
		// 基于 Clang 编译数据库
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-clang", Priority: 1, Enabled: false},
			Command: "scip-clang", Args: []string{"--compdb-path=compile_commands.json"},
			Languages:   []string{"c", "cpp"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// Rust — 通过 rust-analyzer 内建 SCIP 输出能力
		// 仓库：https://github.com/rust-lang/rust-analyzer
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "rust-analyzer-scip", Priority: 1, Enabled: false},
			Command: "rust-analyzer", Args: []string{"scip"},
			Languages:   []string{"rust"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// --- 社区维护的索引器 ---

		// Dart — https://github.com/Workiva/scip-dart
		// 基于 Workiva scip-dart，使用 Dart 分析器
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-dart", Priority: 1, Enabled: false},
			Command: "scip-dart", Languages: []string{"dart"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},

		// PHP — https://github.com/davidrjenni/scip-php
		{ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "scip-php", Priority: 1, Enabled: false},
			Command: "scip-php", Languages: []string{"php"},
			HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}}},
	}
}

// NewProviderFromConfig creates a SCIP Provider from a config entry.
// Returns nil if the config is disabled or has no Languages.
func NewProviderFromConfig(cfg *semtypes.SCIPProviderConfig, timeoutSec int, logger *zap.Logger) *Provider {
	if !cfg.Enabled || len(cfg.Languages) == 0 {
		return nil
	}
	p := NewProvider(cfg.Command, cfg.Args, cfg.Languages, timeoutSec, logger)
	if len(cfg.HealthCheck) > 0 {
		p.healthCheck = make([]semtypes.HealthCheckSpec, len(cfg.HealthCheck))
		copy(p.healthCheck, cfg.HealthCheck)
	}
	return p
}
