package semtypes

// ProviderStatus 语义服务运行状态结构体，用于监控/状态查询接口返回
type ProviderStatus struct {
	Name            string        `json:"name"`                       // 服务名称（LSP服务带lsp-前缀）
	Language        string        `json:"language"`                   // 对应支持的语言
	Status          string        `json:"status"`                     // "ready", "unavailable", "error"
	HealthError     string        `json:"health_error,omitempty"`     // HealthCheck 失败时的错误信息
	CoveragePercent float64       `json:"coverage_percent,omitempty"` // 上次执行语义覆盖率，无结果时省略
	LastResult      *EnrichResult `json:"last_result,omitempty"`      // 上次完整增强结果对象，无结果时省略
}

// EnrichResult 单次语义增强执行的统计结果结构体，可序列化JSON输出
type EnrichResult struct {
	Provider         string  `json:"provider"`          // 执行本次增强的服务名称
	Language         string  `json:"language"`          // 处理的目标语言
	EdgesConfirmed   int     `json:"edges_confirmed"`   // 确认生效的高可信关联边（标记EXTRACTED）
	EdgesRefuted     int     `json:"edges_refuted"`     // 识别为误报并删除的脏边
	EdgesAdded       int     `json:"edges_added"`       // 本次扫描新增的代码引用关联边
	NodesEnriched    int     `json:"nodes_enriched"`    // 补充语义元数据的代码节点总数
	SymbolsCovered   int     `json:"symbols_covered"`   // 成功解析的有效符号数量
	SymbolsTotal     int     `json:"symbols_total"`     // 文件内全部待解析符号总数
	CoveragePercent  float64 `json:"coverage_percent"`  // 符号语义覆盖率百分比
	DurationMs       int64   `json:"duration_ms"`       // 本次增强执行耗时，单位毫秒
	SemanticUpgrades int     `json:"semantic_upgrades"` // 语义匹配升级数(不依赖精确 ID 匹配,按 name+file 升级 UNRS stub)
}
