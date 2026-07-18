package semtypes

import "encoding/json"

// CMDHealthCheckSpec 定义了基于命令行输出探测的配置。
// Args 为空时仅检查 exit 0 而不检查输出内容。
//
// 匹配模式支持前缀语法：
//
//	"regex:<expr>"  正则匹配，如 "regex:gopls v\d+\.\d+"
//	"string:<sub>"  子串匹配（显式声明）
//	"<sub>"         默认子串匹配（向后兼容）
type CMDHealthCheckSpec struct {
	Command          string   `mapstructure:"command" yaml:"command,omitempty"`                       // 可选：指定要检查的命令，空则用 Provider 主命令
	Args             []string `mapstructure:"args" yaml:"args"`                                     // 传给二进制的参数列表，如 []string{"--version"}
	ExpectOutput     string   `mapstructure:"expect_output" yaml:"expect_output,omitempty"`         // 期望输出匹配模式（白名单，支持 regex:/string: 前缀）
	UnexpectedOutput string   `mapstructure:"unexpected_output" yaml:"unexpected_output,omitempty"` // 禁止输出匹配模式（黑名单，支持 regex:/string: 前缀）
}

// HealthCheckStrategy 表示健康检查的执行策略。
type HealthCheckStrategy string

const (
	HealthCheckCMD HealthCheckStrategy = "cmd"
	HealthCheckLSP HealthCheckStrategy = "lsp"
)

// LSPHealthCheckSpec 表示通过 LSP 协议执行的健康检查附加参数。
type LSPHealthCheckSpec struct {
	WorkspaceRoot         string          `mapstructure:"workspace_root" yaml:"workspace_root,omitempty"`
	InitializationOptions json.RawMessage `mapstructure:"initialization_options" yaml:"initialization_options,omitempty"`
	// ProjectConfigFiles 声明该 LSP 正常工作所需的项目配置文件模式列表（filepath.Glob 格式）。
	// 健康检查时会验证 workspace 中至少存在其中一个文件。
	// 为空表示该 LSP 不需要特定项目文件（如 pyright 单文件即可工作）。
	ProjectConfigFiles []string `mapstructure:"project_config_files" yaml:"project_config_files,omitempty"`
}

// HealthCheckSpec 定义了健康检查的通用配置和策略分支。
// Strategy 决定使用哪种检测策略，对应的配置参数在 CMD 或 LSP 分支中。
type HealthCheckSpec struct {
	OS       []string            `mapstructure:"os" yaml:"os,omitempty"`             // 支持的操作系统列表（如 "windows", "linux", "darwin"），为空表示所有系统均支持
	Strategy HealthCheckStrategy `mapstructure:"strategy" yaml:"strategy,omitempty"` // 健康检查策略，空值或 command 表示命令输出探测，lsp 表示通过 LSP 握手探测

	// 策略分支：根据 Strategy 的值，只有其中一个字段会生效
	CMD *CMDHealthCheckSpec `mapstructure:"cmd" yaml:"cmd,omitempty"` // Command 策略的附加参数，strategy 为空或 command 时生效
	LSP *LSPHealthCheckSpec `mapstructure:"lsp" yaml:"lsp,omitempty"` // LSP 策略的附加参数，strategy 为 lsp 时生效
}

// GetCMDArgs 从 HealthCheckSpec 中提取命令行参数。
func (s *HealthCheckSpec) GetCMDArgs() []string {
	if s.CMD != nil {
		return s.CMD.Args
	}
	return nil
}

// GetCMDSpecs 从 HealthCheckSpec 中提取 Command 策略的参数。
func (s *HealthCheckSpec) GetCMDSpecs() ([]string, string, string) {
	if s.CMD != nil {
		return s.CMD.Args, s.CMD.ExpectOutput, s.CMD.UnexpectedOutput
	}
	return nil, "", ""
}
