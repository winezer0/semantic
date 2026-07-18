package semtypes

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ProviderConfigEntry 是所有语义 Provider 配置条目的公共基础字段。
// TSTypesProviderConfig / SCIPProviderConfig / LSPProviderConfig 均通过内嵌此结构
// 继承 Name / Enabled / Priority 三个通用属性，避免字段重复声明。
type ProviderConfigEntry struct {
	// 服务名称
	Name string `mapstructure:"name" yaml:"name"`
	// 是否启用该服务提供方
	Enabled bool `mapstructure:"enabled" yaml:"enabled"`
	// 服务优先级，数值越小优先级越高
	Priority int `mapstructure:"priority" yaml:"priority,omitempty"`
}

// TSTypesProviderConfig 进程内 AST 类型解析器（tstypes）的配置项。
// 纯进程内运行，不依赖外部二进制，可用于关闭或调整特定语言的解析优先级。
type TSTypesProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
}

// GoAnalysisProviderConfig go/types 编译器级 Go 语义 Provider 配置项。
// 基于 go/packages + go/types 真实编译加载 Go 代码，精度远超 AST。
// Mode 可选：typecheck（类型检查，~5-10s）、callgraph（含 SSA+VTA 调用图，~15-30s）。
// 仅在 go 二进制在 PATH 中可用时激活。
type GoAnalysisProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
	// 运行模式：typecheck（默认）或 callgraph
	Mode string `mapstructure:"mode" yaml:"mode,omitempty"`
	// HealthCheck 健康检查检测项列表。空时走默认三级级联探测（--version → version → 短时启动）。
	// 示例：[]{Args: "version", ExpectOutput: "go"} 表示执行 `go version` 并检查输出含 "go"。
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
}

// SCIPProviderConfig SCIP 离线批量索引器配置项。
// 通过启动外部 scip-* 二进制（scip-go / scip-typescript / scip-python 等）执行离线语义索引。
type SCIPProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	Command             string   `mapstructure:"command" yaml:"command"`
	Args                []string `mapstructure:"args" yaml:"args,omitempty"`
	Languages           []string `mapstructure:"languages" yaml:"languages"`
	// HealthCheck 健康检查检测项列表。空时走默认三级级联探测。
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
}

// LSPProviderConfig 描述单个LSP语言服务的启动配置、支持语言、以及路由匹配文件后缀
// 通过启动外部 LSP 二进制（gopls / tsserver / rust-analyzer 等）执行在线语义查询。
// 该结构体是配置注册、运行时路由的唯一可信数据源：
// 1. 用于 gortex daemon / gortex mcp / gortex server 加载默认内置服务配置
// 2. 运行时路由模块根据文件后缀，首次访问时创建对应语言的请求处理器Provider
type LSPProviderConfig struct {
	ProviderConfigEntry `mapstructure:",squash" yaml:",inline"`
	// Command 守护进程要拉起的可执行程序名，例如 rust-analyzer、typescript-language-server、pyright-langserver
	Command string `mapstructure:"command" yaml:"command,omitempty"`
	// Args 启动命令的后置参数；绝大多数语言服务使用标准stdio通信，需要--stdio这类参数都放在这里
	Args []string `mapstructure:"args" yaml:"args,omitempty"`
	// Languages 该服务能处理的内部语言编码集合，管理器基于该字段做多语言优先级路由
	Languages []string `mapstructure:"languages" yaml:"languages"`
	// Daemon 标记是否需要在多次语义增强流程之间常驻持有该LSP服务
	// 现有所有语言服务常驻都能提升性能，该字段预留用于未来精细化调优
	Daemon bool `mapstructure:"daemon" yaml:"daemon,omitempty"`
	// MaxParallel 该服务允许并发处理的LSP请求上限；10是安全基准值
	// gopls、rust-analyzer均可稳定承载10个并行请求，不会出现背压阻塞
	MaxParallel int `mapstructure:"max_parallel" yaml:"max_parallel,omitempty"`
	// Env 为该 LSP 子进程追加环境变量，格式为 KEY=VALUE，会追加到守护进程自身环境变量中
	// 内置默认配置均为空；仅用户在.gortex.yaml自定义服务时填充（例如为jdtls指定JAVA_HOME）
	Env []string `mapstructure:"env" yaml:"env,omitempty"`
	// Connect 非空时切换为被动连接模式，不再通过Command+Args拉起本地子进程
	// Gortex会主动连接指定网络端点，基于TCP/Unix套接字收发JSON-RPC消息
	// 设计用途：与IDE共用一套已启动的LSP服务，避免每种语言重复创建200~500MB的独立子进程
	Connect *ConnectConfig `mapstructure:"connect" yaml:"connect,omitempty"`
	// HealthCheck 健康检查检测项列表。空时走默认三级级联探测。
	// 示例：[]{Args: "version", ExpectOutput: "gopls"}
	HealthCheck []HealthCheckSpec `mapstructure:"health_check" yaml:"health_check,omitempty"`
	// DependsOn 该 LSP 依赖的其他二进制及其验证参数列表。
	// HealthCheck 会先逐个执行 exec.Command(dep, args...)，全部 exit 0 才继续后续检查。
	DependsOn []CMDHealthCheckSpec `mapstructure:"depends_on" yaml:"depends_on,omitempty"`
	// Preflights 声明该 Provider 启动前需要的预检任务名称列表。
	// 按照列表顺序依次执行。
	Preflights []string `mapstructure:"preflights" yaml:"preflights,omitempty"`
	// Extensions 触发路由到该服务的文件后缀（带前置点号），运行时路由依赖此字段分发文件
	Extensions []string
	// LanguageIDs 文件后缀映射LSP标准languageId，用于didOpen消息；无匹配后缀时，兜底使用Languages数组第一个值
	LanguageIDs map[string]string
	// AlternativeCommands 备用可执行程序列表，主Command在环境变量PATH找不到时依次尝试，第一个能找到的生效
	// 适配多安装渠道场景，比如npm全局安装的tsserver与typescript-language-server二选一
	AlternativeCommands []ServerAlt
	// InitializationOptions LSP初始化initialize请求携带的服务专属配置参数
	// jdtls会在此配置Maven/Gradle工程导入规则，让服务完整解析依赖，避免仅加载JRE的空白工程模式
	// gopls、rust-analyzer等无特殊需求的服务置空nil即可
	InitializationOptions json.RawMessage `json:"initializationOptions,omitempty"`
	// InitDelay 在发送 initialized 通知后，强制等待的时间（秒）。
	// 用于适配那些不发送进度通知但需要时间初始化的旧版或简易 LSP。默认值为 0。
	InitDelay int `mapstructure:"init_delay" yaml:"init_delay,omitempty"`
	// InitTimeout 等待 LSP 服务端通过 $/progress 报告后台任务完成的最大超时时间（秒）。
	// 如果为 0，则不等待进度通知。对于需要长时间索引的服务（如 rust-analyzer），建议设置为 30 或更高。
	InitTimeout int `mapstructure:"init_timeout" yaml:"init_timeout,omitempty"`
}

// ConnectConfig LSP 被动连接配置。
// 存放于此而非 lsp 包，目的是规避循环导入依赖（lsp 包依赖 lsptypes 中的 Provider / EnrichResult 类型）。
type ConnectConfig struct {
	// 通信网络类型，取值为 tcp / unix
	Network string `mapstructure:"network" yaml:"network"`
	// 服务监听地址，tcp 格式如 127.0.0.1:8080，unix 为本地套接字文件路径
	Address string `mapstructure:"address" yaml:"address"`
	// 连接失败时是否降级为本地拉起子进程
	FallbackSpawn bool `mapstructure:"fallback_spawn" yaml:"fallback_spawn,omitempty"`
}

// ServerAlt 语言服务的备用启动命令配置
type ServerAlt struct {
	Command string   // 备用可执行程序名
	Args    []string // 备用启动参数列表
}

// Validate 校验ConnectSpec配置合法性，返回明显配置错误
// 合法配置返回nil；非法配置返回字段缺失/格式错误描述
// 接收者为nil代表未开启被动连接，无报错，直接使用本地拉起进程模式
func (c *ConnectConfig) Validate() error {
	if c == nil {
		return nil
	}
	if strings.TrimSpace(c.Network) == "" && strings.TrimSpace(c.Address) == "" {
		return fmt.Errorf("lsp.connect: network and address are required")
	}
	if strings.TrimSpace(c.Network) == "" {
		return fmt.Errorf("lsp.connect: network is required (tcp or unix)")
	}
	if strings.TrimSpace(c.Address) == "" {
		return fmt.Errorf("lsp.connect: address is required")
	}
	switch strings.ToLower(strings.TrimSpace(c.Network)) {
	case "tcp", "tcp4", "tcp6", "unix":
	default:
		return fmt.Errorf("lsp.connect: unsupported network %q (want tcp or unix)", c.Network)
	}
	return nil
}
