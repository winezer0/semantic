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
