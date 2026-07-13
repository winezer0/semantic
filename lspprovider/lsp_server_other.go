package lspprovider

import "github.com/winezer0/semantic/semtypes"

var DefaultRubyLSPServers = []semtypes.LSPProviderConfig{
	{
		// Ruby 官方ruby-lsp
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "ruby-lsp",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "ruby-lsp",
		Languages:  []string{"ruby"},
		Extensions: []string{".rb", ".rake"},
		LanguageIDs: map[string]string{
			".rb":   "ruby",
			".rake": "ruby",
		},
		Daemon:      true,
		MaxParallel: 6,
		// TODO 未进行安装检测 // 安装需要ruby环境支持
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
	{
		// Ruby 官方ruby-lsp
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "solargraph",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "solargraph",
		Args:       []string{"stdio"},
		Languages:  []string{"ruby"},
		Extensions: []string{".rb", ".rake"},
		LanguageIDs: map[string]string{
			".rb":   "ruby",
			".rake": "ruby",
		},
		Daemon:      true,
		MaxParallel: 6,
		// TODO 未进行安装检测 // 安装需要ruby环境支持
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultLuaLSPServers = []semtypes.LSPProviderConfig{
	{
		// Lua 语言服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "lua-language-server",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "lua-language-server",
		Languages:  []string{"lua"},
		Extensions: []string{".lua"},
		LanguageIDs: map[string]string{
			".lua": "lua",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:\d+\.\d+\.\d+`,
		}}},
	},
}

var DefaultSwiftLSPServers = []semtypes.LSPProviderConfig{
	{
		// Swift sourcekit-lsp（苹果官方）
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "sourcekit-lsp",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "sourcekit-lsp",
		Languages:  []string{"swift"},
		Extensions: []string{".swift"},
		LanguageIDs: map[string]string{
			".swift": "swift",
		},
		Daemon:      true,
		MaxParallel: 6,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultHaskellLSPServers = []semtypes.LSPProviderConfig{
	{
		// Haskell 语言服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "haskell-language-server",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "haskell-language-server-wrapper",
		Args:       []string{"--lsp"},
		Languages:  []string{"haskell"},
		Extensions: []string{".hs", ".lhs"},
		LanguageIDs: map[string]string{
			".hs":  "haskell",
			".lhs": "haskell",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultElixirLSPServers = []semtypes.LSPProviderConfig{
	{
		// Elixir 语言服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "elixir-ls",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "elixir-ls",
		Languages:  []string{"elixir"},
		Extensions: []string{".ex", ".exs"},
		LanguageIDs: map[string]string{
			".ex":  "elixir",
			".exs": "elixir",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultOCamlLSPServers = []semtypes.LSPProviderConfig{
	{
		// OCaml ocamllsp
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "ocamllsp",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "ocamllsp",
		Languages:  []string{"ocaml"},
		Extensions: []string{".ml", ".mli"},
		LanguageIDs: map[string]string{
			".ml":  "ocaml",
			".mli": "ocaml",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultZigLSPServers = []semtypes.LSPProviderConfig{
	{
		// Zig zls LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "zls",
			Priority: 5,
			Enabled:  true,
		},
		Command:    "zls",
		Languages:  []string{"zig"},
		Extensions: []string{".zig", ".zon"},
		LanguageIDs: map[string]string{
			".zig": "zig",
			".zon": "zig",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultHclLSPServers = []semtypes.LSPProviderConfig{
	{
		// Terraform HCL 基础设施配置语言
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "terraform-ls",
			Priority: 6,
			Enabled:  true,
		},
		Command:    "terraform-ls",
		Args:       []string{"serve"},
		Languages:  []string{"hcl"},
		Extensions: []string{".tf", ".tfvars"},
		LanguageIDs: map[string]string{
			".tf":     "terraform",
			".tfvars": "terraform-vars",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:\d+\.\d+\.\d+`,
		}}},
	},
}

var DefaultYamlLSPServers = []semtypes.LSPProviderConfig{
	{
		// YAML配置文件LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "yaml-language-server",
			Priority: 7,
			Enabled:  true,
		},
		Command:    "yaml-language-server",
		Args:       []string{"--stdio"},
		Languages:  []string{"yaml"},
		Extensions: []string{".yaml", ".yml"},
		LanguageIDs: map[string]string{
			".yaml": "yaml",
			".yml":  "yaml",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{Args: []string{"--version"}}}},
	},
}

var DefaultJSONLSPServers = []semtypes.LSPProviderConfig{
	{
		// JSON/JSONC 配置文件LSP
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "vscode-json-language-server",
			Priority: 7,
			Enabled:  true,
		},
		Command:    "vscode-json-language-server",
		Args:       []string{"--stdio"},
		Languages:  []string{"json"},
		Extensions: []string{".json", ".jsonc"},
		LanguageIDs: map[string]string{
			".json":  "json",
			".jsonc": "jsonc",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: "input stream",
		}}},
	},
}

var DefaultBashLSPServers = []semtypes.LSPProviderConfig{
	{
		// Shell/Bash脚本语言服务
		ProviderConfigEntry: semtypes.ProviderConfigEntry{
			Name:     "bash-language-server",
			Priority: 7,
			Enabled:  true,
		},
		Command:    "bash-language-server",
		Args:       []string{"start"},
		Languages:  []string{"bash"},
		Extensions: []string{".sh", ".bash"},
		LanguageIDs: map[string]string{
			".sh":   "shellscript",
			".bash": "shellscript",
		},
		Daemon:      true,
		MaxParallel: 4,
		HealthCheck: []semtypes.HealthCheckSpec{{CMD: &semtypes.CMDHealthCheckSpec{
			Args:         []string{"--version"},
			ExpectOutput: `regex:\d+\.\d+\.\d+`,
		}}},
	},
}
