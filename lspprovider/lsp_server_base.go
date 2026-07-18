package lspprovider

import (
	"encoding/json"

	"github.com/winezer0/semantic/semtypes"
)

// JdtlsTrustBuildEnv 环境变量
// JdtlsTrustBuildEnv 配置为真值（1 / true）时，jdtls开启完整工程构建解析：
// 自动导入Maven/Gradle工程、自动增量编译构建。默认关闭：
// 导入与自动构建会执行目标仓库内的构建脚本（Gradle脚本会直接运行仓库内自定义代码），存在代码执行风险；
// 仅在完全信任待索引仓库时开启该功能
const JdtlsTrustBuildEnv = "GORTEX_LSP_JDTLS_TRUST_BUILD"

// jdtlsSafeInitOptions jdtls安全模式初始化参数（默认启用）
// 仅加载JRE标准类库，完全禁用Maven/Gradle工程导入、自动构建功能
// 符号解析能力受限（jdtls会创建虚拟空白工程），但索引不受信任Java仓库时不会执行仓库内构建代码
// 如需完整工程解析，需通过 JdtlsTrustBuildEnv 环境变量主动开启构建模式
const jdtlsSafeInitOptions = `{
	"settings": {
		"java": {
			"import": {
				"maven": {"enabled": false},
				"gradle": {"enabled": false}
			},
			"autobuild": {"enabled": false}
		}
	},
	"bundles": [],
	"workspaceFolders": "auto"
}`

// jdtlsBuildInitOptions jdtls完整工程构建模式初始化参数
// 启用Maven/Gradle工程导入、自动增量构建，可完整解析项目三方依赖
// 警告：工程导入与自动构建会执行索引仓库内的构建脚本（Gradle可执行任意自定义代码）
// 仅当运维人员通过 JdtlsTrustBuildEnv 显式信任仓库时，才会下发该套配置
const jdtlsBuildInitOptions = `{
	"settings": {
		"java": {
			"import": {
				"maven": {"enabled": true},
				"gradle": {"enabled": true}
			},
			"autobuild": {"enabled": true}
		}
	},
	"bundles": [],
	"workspaceFolders": "auto"
}`

var DefaultGoLSPServers = []semtypes.LSPProviderConfig{
	{
		// Go语言官方LSP服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "gopls",
			Priority: 3,
			Enabled:  true,
		},
		Command:     "gopls",
		Args:        nil,
		Languages:   []string{"go"},
		Extensions:  []string{".go"},
		LanguageIDs: map[string]string{".go": "go"},
		Daemon:      true,
		MaxParallel: 10,
		// golang.org/x/tools/gopls v0.22.0
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"version"},
			ExpectOutput: "golang.org/x/tools/gopls",
		}}},
	},
}

var DefaultJsTsLSPServers = []semtypes.LSPProviderConfig{
	{
		// TypeScript/JavaScript 官方主流LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "typescript-language-server",
			Priority: 5,
			Enabled:  true,
		},
		Command:   "typescript-language-server",
		Args:      []string{"--stdio"},
		Languages: []string{"typescript", "javascript"},
		Extensions: []string{
			".ts", ".tsx", ".mts", ".cts",
			".js", ".jsx", ".mjs", ".cjs",
		},
		LanguageIDs: map[string]string{
			".ts":  "typescript",
			".tsx": "typescriptreact",
			".mts": "typescript",
			".cts": "typescript",
			".js":  "javascript",
			".jsx": "javascriptreact",
			".mjs": "javascript",
			".cjs": "javascript",
		},
		Daemon:      true,
		MaxParallel: 10,
		// typescript-language-server 依赖 tsserver 提供底层 TypeScript 语义分析
		DependsOn: []semtypes.CMDHealthCheckSpec{{Command: "tsserver", Args: []string{"--version"}}},
		HealthCheck: []semtypes.HealthCheckSpec{{
			Strategy: semtypes.HealthCheckLSP,
			CMD:      &semtypes.CMDHealthCheckSpec{Args: []string{"--stdio"}},
			LSP:      &semtypes.LSPHealthCheckSpec{ProjectConfigFiles: []string{"tsconfig.json", "jsconfig.json"}},
		}},
	},
	{
		// tsgo：Go原生实现的轻量TS编译器LSP
		// 优先级低于typescript-language-server，系统同时存在两套服务时默认不启用；
		// 用户可在.gortex.yaml调高优先级手动切换
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "tsgo",
			Priority: 6,
			Enabled:  true,
		},
		Command:   "tsgo",
		Args:      []string{"--lsp", "--stdio"},
		Languages: []string{"typescript", "javascript"},
		Extensions: []string{
			".ts", ".tsx", ".mts", ".cts",
			".js", ".jsx", ".mjs", ".cjs",
		},
		LanguageIDs: map[string]string{
			".ts":  "typescript",
			".tsx": "typescriptreact",
			".mts": "typescript",
			".cts": "typescript",
			".js":  "javascript",
			".jsx": "javascriptreact",
			".mjs": "javascript",
			".cjs": "javascript",
		},
		Daemon:      true,
		MaxParallel: 10,
		//Version 7.0.0-dev.20260621.1
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:Version\s+\d+\.\d+`,
		}}},
	},
}

var DefaultPyLSPServers = []semtypes.LSPProviderConfig{
	{
		// Python官方推荐pyright静态类型检查LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "pyright",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "pyright-langserver",
		Args:       []string{"--stdio"},
		Languages:  []string{"python"},
		Extensions: []string{".py", ".pyi"},
		LanguageIDs: map[string]string{
			".py":  "python",
			".pyi": "python",
		},
		Daemon:      true,
		MaxParallel: 10,
		AlternativeCommands: []semtypes.ServerAlt{
			// 备用服务：主程序找不到时依次尝试jedi、pylsp
			{Command: "jedi-language-server"},
			{Command: "pylsp"},
		},
		// LSP 握手验证 — pyright 以 --stdio 启动后静默等待客户端请求，
		// 文本匹配不可靠，使用 initialize/initialized 完整握手确认服务可用。
		HealthCheck: []semtypes.HealthCheckSpec{{
			Strategy: semtypes.HealthCheckLSP,
			CMD: &semtypes.CMDHealthCheckSpec{
				Args: []string{"--stdio"},
			},
		}},
	},
	{
		// pyrefly：Meta开源Rust实现Python类型检查器（Pyre继任）
		// 优先级低于pyright，共存时默认不启用，需用户手动调高优先级
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "pyrefly",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "pyrefly",
		Args:       []string{"lsp"},
		Languages:  []string{"python"},
		Extensions: []string{".py", ".pyi"},
		LanguageIDs: map[string]string{
			".py":  "python",
			".pyi": "python",
		},
		Daemon:      true,
		MaxParallel: 10,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:pyrefly\s+\d+\.\d+`,
		}}},
	},
}

var DefaultRustLSPServers = []semtypes.LSPProviderConfig{
	{
		// Rust 官方rust-analyzer
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "rust-analyzer",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "rust-analyzer",
		Languages:  []string{"rust"},
		Extensions: []string{".rs"},
		LanguageIDs: map[string]string{
			".rs": "rust",
		},
		Daemon:      true,
		MaxParallel: 8,
		InitializationOptions: json.RawMessage(`{
			"cargo": {
				"buildScripts": {
					"enable": true
				},
				"allFeatures": true
			},
			"checkOnSave": {
				"enable": true
			},
			"procMacro": {
				"enable": true
			}
		}`),
		InitDelay:   10, // 强制等待 10 秒
		InitTimeout: 30, // rust-analyzer 需要较长时间进行后台索引
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:rust-analyzer\s+\d+\.\d+\.\d+`,
		}}},
		Preflights: []string{"cargo-check"},
	},
}

var DefaultCLangLSPServers = []semtypes.LSPProviderConfig{
	{
		// C/C++/ObjC 主流clangd LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "clangd",
			Priority: 5,
			Enabled:  true,
		},
		Command: "clangd",
		// clangd C/C++ LSP 语义分析专用启动参数
		// --background-index：后台异步构建全局符号索引，大工程继承/跨文件引用查询结果完整准确
		// --header-insertion=never：禁用自动添加#include，只读解析代码，不产生源码修改，避免污染测试数据
		// --completion-style=detailed：补全接口返回完整符号元数据（完整签名、泛型、重载、注释） 未测试
		// --limit-results=0：关闭查询结果条数限制，输出全部符号关联数据 默认值100/1000
		Args:      []string{"--background-index", "--header-insertion=never"},
		Languages: []string{"c", "cpp", "objc", "objcpp"},
		Extensions: []string{
			".c", ".h",
			".cc", ".cpp", ".cxx", ".c++",
			".hh", ".hpp", ".hxx", ".h++",
			".m", ".mm",
		},
		LanguageIDs: map[string]string{
			".c":   "c",
			".h":   "c",
			".cc":  "cpp",
			".cpp": "cpp",
			".cxx": "cpp",
			".c++": "cpp",
			".hh":  "cpp",
			".hpp": "cpp",
			".hxx": "cpp",
			".h++": "cpp",
			".m":   "objective-c",
			".mm":  "objective-cpp",
		},
		Daemon:      true,
		MaxParallel: 6, // C++索引开销大，并发限制更低
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:clangd\s+version\s+\d+\.\d+\.\d+`,
		}}},
	},
}

var DefaultJavaLSPServers = []semtypes.LSPProviderConfig{
	{
		// Java jdtls 语言服务
		// 默认安全模式：禁用Maven/Gradle导入、自动构建，避免执行不可信仓库构建脚本
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "jdtls",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "jdtls",
		Languages:  []string{"java"},
		Extensions: []string{".java"},
		LanguageIDs: map[string]string{
			".java": "java",
		},
		Daemon:      true,
		MaxParallel: 6,
		// jdtls 的初始化配置说明：默认采用安全模式 jdtlsSafeInitOptions
		// 安全模式下禁用 Maven/Gradle 工程导入、自动增量构建，索引不受信任的Java代码仓库时，不会执行仓库内构建脚本
		// 完整工程解析模式会执行仓库自身构建流程（导入阶段运行Gradle脚本、自动构建会编译源码），存在代码执行风险
		// 如需开启完整构建解析，必须通过环境变量 GORTEX_LSP_JDTLS_TRUST_BUILD 手动启用，
		// 逻辑详见 effectiveInitializationOptions 函数
		InitializationOptions: json.RawMessage(jdtlsSafeInitOptions),
		// jdtls --validate-java-version 不会自动退出，会卡在监听服务中阻塞后续检测
		// 改用 -h 打印帮助信息即退出，用 ExpectOutput 确认正常运行
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"-h"},
			ExpectOutput: "usage:",
		}}},
	},
}

var DefaultKotlinLSPServers = []semtypes.LSPProviderConfig{
	{
		// Kotlin 官方语言服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "kotlin-language-server",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "kotlin-language-server",
		Languages:  []string{"kotlin"},
		Extensions: []string{".kt", ".kts"},
		LanguageIDs: map[string]string{
			".kt":  "kotlin",
			".kts": "kotlin",
		},
		Daemon:      true,
		MaxParallel: 6,
		// 没有参数，随便输入参数会提示参数未定义
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: "parameter was defined",
		}}},
	},
}

var DefaultPhpLSPServers = []semtypes.LSPProviderConfig{
	{
		// PHP phpactor
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "phpactor",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "phpactor",
		Args:       []string{"language-server"},
		Languages:  []string{"php"},
		Extensions: []string{".php"},
		LanguageIDs: map[string]string{
			".php": "php",
		},
		Daemon:              true,
		MaxParallel:         6,
		AlternativeCommands: []semtypes.ServerAlt{},
		// Phpactor 2026.05.30.2
		// 使用 LSP 握手验证：phpactor --version 在 Windows 上不会自动退出，
		// 改用 initialize/initialized 完整握手，跨平台更可靠。
		HealthCheck: []semtypes.HealthCheckSpec{{
			Strategy: semtypes.HealthCheckLSP,
			CMD: &semtypes.CMDHealthCheckSpec{
				Args: []string{"language-server"},
			},
		}},
	},
	{
		// PHP intelephense
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "intelephense",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "intelephense",
		Args:       []string{"--stdio"},
		Languages:  []string{"php"},
		Extensions: []string{".php"},
		LanguageIDs: map[string]string{
			".php": "php",
		},
		Daemon:              true,
		MaxParallel:         6,
		AlternativeCommands: []semtypes.ServerAlt{},
		// intelephense 是 Node.js 实现的 PHP LSP，通过 LSP 握手验证服务可用性
		HealthCheck: []semtypes.HealthCheckSpec{{
			Strategy: semtypes.HealthCheckLSP,
			CMD: &semtypes.CMDHealthCheckSpec{
				Args: []string{"--stdio"},
			},
		}},
	},
}

var DefaultCsharpLSPServers = []semtypes.LSPProviderConfig{
	{
		// C# omnisharp LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "omnisharp",
			Priority: 5,
			Enabled:  true,
		},
		Command: "omnisharp",
		// --lsp：指定OmniSharp以LSP语言服务器模式运行，提供标准LSP语义、诊断、符号查询接口
		// --no-msbuild：禁用MSBuild项目解析逻辑，跳过csproj/sln加载、SDK/编译缓存扫描
		// 优势：规避多版本.NET SDK MSBuild兼容校验卡死、目录递归扫描长时间阻塞问题，大幅缩短初始化耗时
		// 限制：仅支持单文件语法/基础语义分析，无法识别跨文件类型、NuGet包、项目框架依赖，无完整项目级诊断
		Args:       []string{"-lsp", "--no-msbuild"},
		Languages:  []string{"csharp"},
		Extensions: []string{".cs"},
		LanguageIDs: map[string]string{
			".cs": "csharp",
		},
		Daemon:      true,
		MaxParallel: 6,
		// OmniSharp 不支持 --version，通过 LSP 握手（initialize → initialized）验证服务可用性
		// omnisharp 需要 .csproj 或 .sln 文件才能理解项目结构，进行跨文件语义分析
		HealthCheck: []semtypes.HealthCheckSpec{{
			Strategy: semtypes.HealthCheckLSP,
			CMD: &semtypes.CMDHealthCheckSpec{
				Args: []string{"-lsp", "--no-msbuild"},
			},
			LSP: &semtypes.LSPHealthCheckSpec{
				ProjectConfigFiles: []string{"*.csproj", "*.sln"},
			},
		}},
	},
}
