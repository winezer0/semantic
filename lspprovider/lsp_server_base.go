package lspprovider

import (
	"encoding/json"

	"github.com/winezer0/semantic/semtypes"
)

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
