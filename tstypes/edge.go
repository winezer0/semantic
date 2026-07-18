package tstypes

import (
	"strings"

	"github.com/winezer0/codeindex/graph/graph_store"
	"github.com/winezer0/parser/basetypes"
)

// confirmAST 为经过本引擎解析确认的关联边打上 tree-sitter AST 来源标记：
// 来源类型设为 OriginASTResolved（区别于编译器级别的 lsp_* 来源，仅基于作用域推导、未经过类型校验），
// 将置信度提升至AST预设上限，记录数据源标识。不会降低已有AST及更高可信度的边，返回本次是否修改了边信息。
func (a *applier) confirmAST(e *basetypes.Edge) bool {
	// 如果边已经有 semantic_source 标记，并且已经是正确的 provider，我们不做覆盖
	if e.Meta != nil && e.Meta[basetypes.MetaSemanticSource] == a.provider {
		return false
	}
	// 如果边已经有更高等级的来源（LSP等级），我们不做覆盖
	if basetypes.OriginRank(effectiveOrigin(e)) > basetypes.OriginRank(basetypes.OriginASTResolved) {
		return false
	}
	// 执行更新，设置 origin、confidence 和 semantic_source
	a.persistConfirmedAST(e)
	return true
}

// persistConfirmedAST 统一写入AST来源完整属性包：来源类型、置信度、置信度标签、数据源元信息，
// 兼容内存/磁盘存储后端；磁盘后端中边对象是副本，必须持久化全量属性避免修改丢失。
func (a *applier) persistConfirmedAST(e *basetypes.Edge) {
	a.g.SetEdgeProvenance(e, basetypes.OriginASTResolved)
	if e.Confidence < astConfidence {
		e.Confidence = astConfidence
	}
	e.ConfidenceLabel = confidenceLabelFor(e.Kind, e.Confidence)
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = a.provider
	a.persistEdgeRow(e)
}

// persistEdgeRow 持久化已更新的边全部属性。内存存储直接操作原对象无需额外处理；
// 磁盘存储的边为分离副本，需调用后端接口同步置信度、标签、元数据等变更。
func (a *applier) persistEdgeRow(e *basetypes.Edge) {
	if w, ok := a.g.(graph_store.EdgePersister); ok {
		w.PersistEdgeAttributes(e)
	}
}

// addASTEdge 新建一条AST解析来源的关联边，填充固定AST置信度、来源标识、数据源，写入图存储并返回边对象。
func (a *applier) addASTEdge(from, to string, kind basetypes.EdgeKind, file string, line int) *basetypes.Edge {
	e := &basetypes.Edge{
		From:            from,
		To:              to,
		Kind:            kind,
		SourceFile:      file,
		Line:            line,
		Confidence:      astConfidence,
		ConfidenceLabel: confidenceLabelFor(kind, astConfidence),
		Origin:          basetypes.OriginASTResolved,
		Meta: map[string]any{
			basetypes.MetaSemanticSource: a.provider,
		},
	}
	a.g.AddEdge(e)
	return e
}

// claimable 判断当前边是否允许重定向目标节点：
// 未解析占位、外部依赖占位边可直接覆盖；已解析边仅当现有来源可信度低于AST等级时允许替换。
func (a *applier) claimable(e *basetypes.Edge) bool {
	if isStubTarget(e.To, e.Source) {
		return true
	}
	return basetypes.OriginRank(effectiveOrigin(e)) < basetypes.OriginRank(basetypes.OriginASTResolved)
}

// effectiveOrigin 获取边真实来源等级，兼容旧版无Origin字段的历史数据，从元数据自动回填默认来源类型。
func effectiveOrigin(e *basetypes.Edge) string {
	if e.Origin != "" {
		return e.Origin
	}
	sem := ""
	if e.Meta != nil {
		sem, _ = e.Meta[basetypes.MetaSemanticSource].(string)
	}
	return basetypes.OriginTierByEdge(e.Kind, e.Confidence, sem)
}

// isStubTarget 判断目标ID是否为占位节点：包含未解析标记、外部来源的均视为占位。
func isStubTarget(to, source string) bool {
	if basetypes.IsUnresolvedTarget(to) {
		return true
	}
	if source != "" {
		return source != basetypes.SourceLocal
	}
	return false
}

// trailingNameMatches 检查目标 ID 的最后一个名称部分是否与 name 相等。
// 依次尝试：Name 字段、PkgName 末段（import-based stub）、QualName 末段、旧格式回退。
func trailingNameMatches(to, name string) bool {
	if name == "" {
		return false
	}
	tn := basetypes.ParseUnifiedNodeID(to)
	// 统一格式：Name 字段
	if tn.Name != "" {
		return tn.Name == name
	}
	// import-based stub：Name 为空但 PkgName 携带全限定路径（如 testdata.java.iface.VulnRunner）
	if tn.PkgName != "" {
		if idx := strings.LastIndex(tn.PkgName, "."); idx >= 0 {
			return tn.PkgName[idx+1:] == name
		}
		if idx := strings.LastIndex(tn.PkgName, "/"); idx >= 0 {
			return tn.PkgName[idx+1:] == name
		}
		return tn.PkgName == name
	}
	// QualName 末段
	if tn.QualName != "" {
		if idx := strings.LastIndex(tn.QualName, "."); idx >= 0 {
			return tn.QualName[idx+1:] == name
		}
		return tn.QualName == name
	}
	// 旧格式回退
	s := to
	if i := strings.LastIndex(s, "::"); i >= 0 {
		s = s[i+2:]
	}
	if i := strings.LastIndex(s, "."); i >= 0 {
		s = s[i+1:]
	}
	return s == name
}

// confidenceLabelFor 根据关联边类型与置信分值返回置信度标签（新 parser 移除了原 basetypes.ConfidenceLabelFor）
func confidenceLabelFor(kind basetypes.EdgeKind, confidence float64) string {
	switch kind {
	case basetypes.EdgeDefines, basetypes.EdgeImports, basetypes.EdgeContains, basetypes.EdgeExtends,
		basetypes.EdgeMemberOf, basetypes.EdgeImplements, basetypes.EdgeProvides, basetypes.EdgeConsumes,
		basetypes.EdgeMatches, basetypes.EdgeBridges, basetypes.EdgeParamOf, basetypes.EdgeAliases,
		basetypes.EdgeComposes, basetypes.EdgeOverrides, basetypes.EdgeLicensedAs, basetypes.EdgeOwns,
		basetypes.EdgeAuthored, basetypes.EdgeGeneratedBy, basetypes.EdgeDependsOnModule,
		basetypes.EdgePackageWorkspaceMember, basetypes.EdgeCaptures,
		basetypes.EdgeHandlesRoute, basetypes.EdgeProducesTopic, basetypes.EdgeConsumesTopic,
		basetypes.EdgeModelsTable, basetypes.EdgeRendersChild,
		basetypes.EdgeValueFlow, basetypes.EdgeArgOf, basetypes.EdgeReturnsTo,
		basetypes.EdgeConfigures, basetypes.EdgeMounts, basetypes.EdgeExposes,
		basetypes.EdgeDependsOn, basetypes.EdgeUsesEnv,
		basetypes.EdgeReadsEnv, basetypes.EdgeAccessesField,
		basetypes.EdgeCrossRepoImplements, basetypes.EdgeCrossRepoExtends:
		return basetypes.ConfLabelExtracted
	}
	switch {
	case confidence >= 0.9:
		return basetypes.ConfLabelExtracted
	case confidence >= 0.5:
		return basetypes.ConfLabelInferred
	case confidence > 0:
		return basetypes.ConfLabelAmbiguous
	default:
		return basetypes.ConfLabelInferred
	}
}
