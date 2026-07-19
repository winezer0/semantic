package semtypes

// Config 存储语义增强层的配置参数
type Config struct {
	// 是否启用语义增强功能
	Enabled bool `mapstructure:"enabled" yaml:"enabled"`
	// 接口调用超时时间，单位：秒
	TimeoutSeconds int `mapstructure:"timeout_seconds" yaml:"timeout_seconds,omitempty"`
	// RefuteUnconfirmed 是否拒绝处理未确认的数据（功能开发中，暂未启用）
	//RefuteUnconfirmed bool `mapstructure:"refute_unconfirmed" yaml:"refute_unconfirmed,omitempty"`
	// 进程内 AST 类型解析器配置列表
	TSTypes []TSTypesProviderConfig `mapstructure:"tstypes" yaml:"tstypes,omitempty"`
	// go/types 编译器级 Go 语义 Provider 配置列表
	GoAnalysis []GoAnalysisProviderConfig `mapstructure:"goanalysis" yaml:"goanalysis,omitempty"`
	// SCIP 离线批量索引器配置列表
	SCIP []SCIPProviderConfig `mapstructure:"scip" yaml:"scip,omitempty"`
	// LSP 语言服务配置列表
	LSP []LSPProviderConfig `mapstructure:"lsp" yaml:"lsp,omitempty"`
}
