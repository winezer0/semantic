package lspprovider

import (
	"github.com/winezer0/semantic/semtypes"
)

// DefaultLSPConfigs 返回内置 LSP 服务配置列表。
func DefaultLSPConfigs() []semtypes.LSPProviderConfig {

	var allLSPProviderConfigs = [][]semtypes.LSPProviderConfig{
		DefaultGoLSPServers,
		DefaultJsTsLSPServers,
		DefaultPyLSPServers,
		DefaultRustLSPServers,
		DefaultCLangLSPServers,
		DefaultJavaLSPServers,
		DefaultKotlinLSPServers,
		DefaultPhpLSPServers,
		DefaultCsharpLSPServers,
		DefaultRubyLSPServers,
		DefaultLuaLSPServers,
		DefaultSwiftLSPServers,
		DefaultHaskellLSPServers,
		DefaultElixirLSPServers,
		DefaultOCamlLSPServers,
		DefaultZigLSPServers,
		DefaultHclLSPServers,
		DefaultYamlLSPServers,
		DefaultJSONLSPServers,
		DefaultBashLSPServers,
	}

	// 一次性合并所有语言分组
	var DefaultLSPServers []semtypes.LSPProviderConfig
	for _, group := range allLSPProviderConfigs {
		DefaultLSPServers = append(DefaultLSPServers, group...)
	}

	// DefaultLSPServers 内置全部LSP语言服务标准配置列表
	// 每条ServerSpec对应一套语言服务的启动参数、支持后缀、优先级、并发限制等完整规则
	// 优先级规则说明：数值越小优先级越高；同一文件后缀匹配多个服务时，优先选用优先级更低的服务
	//
	// 新增语言服务流程：在此结构体数组添加配置条目，并在程序初始化时将其文件后缀注册到extToSpec映射；
	// 默认配置会自动加载新增服务，用户可通过.gortex.yaml自定义优先级、启动命令等参数
	return DefaultLSPServers
}

// init 初始化默认 LSP 配置索引，确保 extToSpec 和 nameToSpec 在包加载时已构建。
func init() {
	RefreshSpecIndexes(DefaultLSPConfigs())
}
