package scipclient

// SCIPIndex 解析完成后的完整SCIP索引内存结构体
type SCIPIndex struct {
	Documents       []SCIPDocument   `json:"documents"`        // 仓库内所有源码文件索引数据
	ExternalSymbols []SCIPSymbolInfo `json:"external_symbols"` // 外部第三方依赖符号信息
}

// SCIPDocument 代表SCIP索引中单个源码文件
type SCIPDocument struct {
	RelativePath string           `json:"relative_path"` // 文件相对仓库根目录路径
	Occurrences  []SCIPOccurrence `json:"occurrences"`   // 当前文件内所有符号出现位点
	Symbols      []SCIPSymbolInfo `json:"symbols"`       // 当前文件内定义符号的元信息
}

// SCIP 符号角色位掩码常量定义
// 对应 SCIP 协议中的 SymbolRoles 字段，使用位运算组合多个角色
const (
	SymbolRole_Definition     int32 = 1 << 0  // 0x01 - 符号定义位点
	SymbolRole_Reference      int32 = 1 << 1  // 0x02 - 符号引用位点
	SymbolRole_Implementation int32 = 1 << 2  // 0x04 - 接口/抽象方法实现位点
	SymbolRole_Declaration    int32 = 1 << 3  // 0x08 - 符号声明位点（如前向声明）
	SymbolRole_Call           int32 = 1 << 4  // 0x10 - 函数/方法调用位点
	SymbolRole_Type           int32 = 1 << 5  // 0x20 - 类型引用位点
	SymbolRole_Parameter      int32 = 1 << 6  // 0x40 - 函数参数位点
	SymbolRole_Receiver       int32 = 1 << 7  // 0x80 - 方法接收者位点
	SymbolRole_Literal        int32 = 1 << 8  // 0x100 - 字面量引用位点
	SymbolRole_MacroExpansion int32 = 1 << 9  // 0x200 - 宏展开位点
	SymbolRole_Attribute      int32 = 1 << 10 // 0x400 - 属性/注解位点
	SymbolRole_Documentation  int32 = 1 << 11 // 0x800 - 文档引用位点
)

// SCIPOccurrence 记录文件中一处符号出现（定义/引用/实现等）
type SCIPOccurrence struct {
	Range       []int32 `json:"range"`        // 符号位置区间 [起始行,起始列,结束行,结束列]，0下标
	Symbol      string  `json:"symbol"`       // SCIP全局唯一符号标识字符串
	SymbolRoles int32   `json:"symbol_roles"` // 符号角色掩码（定义、引用、实现等位标识）
}

// IsDefinition 判断该符号位点是否为符号定义
// SymbolRole_Definition 常量值 = 1，按位与判断标记位
func (o *SCIPOccurrence) IsDefinition() bool {
	return o.SymbolRoles&SymbolRole_Definition != 0
}

// IsReference 判断该符号位点是否为符号引用
func (o *SCIPOccurrence) IsReference() bool {
	return o.SymbolRoles&SymbolRole_Reference != 0
}

// IsImplementation 判断该符号位点是否为接口实现
func (o *SCIPOccurrence) IsImplementation() bool {
	return o.SymbolRoles&SymbolRole_Implementation != 0
}

// IsDeclaration 判断该符号位点是否为声明
func (o *SCIPOccurrence) IsDeclaration() bool {
	return o.SymbolRoles&SymbolRole_Declaration != 0
}

// IsCall 判断该符号位点是否为函数调用
func (o *SCIPOccurrence) IsCall() bool {
	return o.SymbolRoles&SymbolRole_Call != 0
}

// IsType 判断该符号位点是否为类型引用
func (o *SCIPOccurrence) IsType() bool {
	return o.SymbolRoles&SymbolRole_Type != 0
}

// IsParameter 判断该符号位点是否为参数
func (o *SCIPOccurrence) IsParameter() bool {
	return o.SymbolRoles&SymbolRole_Parameter != 0
}

// IsReceiver 判断该符号位点是否为方法接收者
func (o *SCIPOccurrence) IsReceiver() bool {
	return o.SymbolRoles&SymbolRole_Receiver != 0
}

// IsLiteral 判断该符号位点是否为字面量
func (o *SCIPOccurrence) IsLiteral() bool {
	return o.SymbolRoles&SymbolRole_Literal != 0
}

// StartLine 获取符号起始行号，转为代码编辑器常用1开始下标
// SCIP内部行号为0起始，所以+1转换
func (o *SCIPOccurrence) StartLine() int {
	if len(o.Range) >= 1 {
		return int(o.Range[0]) + 1
	}
	return 0
}

// SCIPSymbolInfo 单个符号完整元数据
type SCIPSymbolInfo struct {
	Symbol        string             `json:"symbol"`        // 全局唯一符号标识
	Documentation []string           `json:"documentation"` // 多行注释文档列表
	Relationships []SCIPRelationship `json:"relationships"` // 与其他符号的关联关系
}

// SCIPRelationship 描述两个符号之间的语义关联关系
type SCIPRelationship struct {
	Symbol           string `json:"symbol"`             // 关联目标符号标识
	IsImplementation bool   `json:"is_implementation"`  // 是否为接口实现关系
	IsReference      bool   `json:"is_reference"`       // 是否为引用关系
	IsTypeDefinition bool   `json:"is_type_definition"` // 是否为类型定义关系
}
