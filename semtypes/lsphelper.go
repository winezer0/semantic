package semtypes

// LSPHelper 用于跨文件解析器在解析阶段驱动 LSP 语义查询
// 解析器会先调用该接口查询 TS/JS/JSX/TSX 相关引用边，再降级到 AST/名称启发式匹配；
// 让具备完整类型感知的编译器（tsserver）处理启发式规则无法正确识别的场景：
// 桶式重导出、声明合并、类型收窄分发、JSX 组件当作调用点等复杂场景。
//
// 该接口定义在 resolver 包，目的是让解析器编译期不依赖 lsp 包，解除循环依赖；
// 索引器会构造接口的具体实现（一般封装 *lspprovider.Provider），通过 Resolver.SetLSPHelper 注入实例。
// 解析器在 resolveEdge 过程中同步调用该接口；
// 接口实现方需要自行对 tsserver 请求做串行限流，并设置单次调用超时，
// 保证卡死的语言服务不会阻塞整个引用解析流程。
type LSPHelper interface {
	// SupportsPath 判断该辅助器是否能处理 relPath 对应文件的查询
	// 实现一般通过文件后缀匹配；返回 false 时解析器直接跳过 LSP 查询逻辑，走降级方案
	SupportsPath(relPath string) bool

	// Definition 查询指定文件、指定行上标识符 name 对应的定义位置
	// 返回定义所在仓库相对路径、定义所在行（从1开始计数）；
	// 服务不可用、请求超时、找不到定义时 ok = false；
	// 上层调用方负责把返回的文件+行号匹配为图数据库节点。
	Definition(relPath string, oneBasedLine int, name string) (defRelPath string, defOneBasedLine int, ok bool)
}
