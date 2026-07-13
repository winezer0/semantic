package symbolmap

// SymbolMap 双向映射容器：外部符号标识 ↔ Gortex 内部节点ID
// 外部标识来源：SCIP URI、Go类型系统对象ID、LSP符号URI等第三方语义体系ID
// 打通第三方语义工具（LSP/SCIP）和内部图数据库的符号 ID 体系，实现跨体系符号关联；
type SymbolMap struct {
	// 外部符号ID → Gortex内部节点ID
	externalToGortex map[string]string
	// Gortex内部节点ID → 外部符号ID（反向索引）
	gortexToExternal map[string]string
}

// NewSymbolMap 创建空的双向符号映射表
func NewSymbolMap() *SymbolMap {
	return &SymbolMap{
		externalToGortex: make(map[string]string),
		gortexToExternal: make(map[string]string),
	}
}

// Add 注册一组双向映射关系：外部符号ID <=> Gortex节点ID
func (m *SymbolMap) Add(externalID, gortexID string) {
	m.externalToGortex[externalID] = gortexID
	m.gortexToExternal[gortexID] = externalID
}

// GortexID 根据外部符号ID 查询对应的Gortex内部节点ID
// 返回：(节点ID, 是否存在映射)
func (m *SymbolMap) GortexID(externalID string) (string, bool) {
	id, ok := m.externalToGortex[externalID]
	return id, ok
}

// ExternalID 根据Gortex内部节点ID 查询绑定的外部符号ID
// 返回：(外部符号ID, 是否存在映射)
func (m *SymbolMap) ExternalID(gortexID string) (string, bool) {
	id, ok := m.gortexToExternal[gortexID]
	return id, ok
}

// Size 返回当前已注册的符号映射总条数
func (m *SymbolMap) Size() int {
	return len(m.externalToGortex)
}
