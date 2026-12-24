package tstypes

import (
	"fmt"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/modelutils/graphcopy"
	"github.com/winezer0/semantic/pathmatch"
)

// replaceASTEdge atomically changes an edge identity and records AST provenance.
func (a *applier) replaceASTEdge(edge *basetypes.Edge, target string, kind basetypes.EdgeKind) error {
	if edge == nil || target == "" || kind == "" {
		return fmt.Errorf("invalid AST edge replacement")
	}
	replacement := graphcopy.CloneEdge(edge)
	replacement.To = target
	replacement.Kind = kind
	replacement.Origin = basetypes.OriginASTResolved
	if replacement.Meta == nil {
		replacement.Meta = make(map[string]any)
	}
	replacement.Meta[basetypes.MetaSemanticSource] = a.provider
	_, err := a.g.ApplyEdgeMutationContext(a.ctx, basetypes.EdgeMutation{
		Replacements: []basetypes.EdgeReplacement{{OldKey: basetypes.EdgeKeyOf(edge), New: replacement}},
	})
	return err
}

// confirmAST 为经过本引擎解析确认的关联边打上 tree-sitter AST 来源标记：
// 来源类型设为 OriginASTResolved（区别于编译器级别的 lsp_* 来源，仅基于作用域推导、未经过类型校验），
// 将置信度提升至AST预设上限，记录数据源标识。不会降低已有AST及更高可信度的边，返回本次是否修改了边信息。
func (a *applier) confirmAST(e *basetypes.Edge) bool {
	// 如果边已经有 semantic_source 标记，并且已经是正确的 provider，我们不做覆盖
	if e.Meta != nil && e.Meta[basetypes.MetaSemanticSource] == a.provider {
		return false
	}
	// 如果边已经有更高等级的来源（LSP等级），我们不做覆盖
	if basetypes.OriginScore(effectiveOrigin(e)) > basetypes.OriginScore(basetypes.OriginASTResolved) {
		return false
	}
	// 执行更新，设置 origin、confidence 和 semantic_source
	a.persistConfirmedAST(e)
	return true
}

// persistConfirmedAST 统一写入AST来源完整属性包：来源类型、置信度、置信度标签、数据源元信息，
// 兼容内存/磁盘存储后端；磁盘后端中边对象是副本，必须持久化全量属性避免修改丢失。
func (a *applier) persistConfirmedAST(e *basetypes.Edge) {
	a.g.SetEdgeProvenanceContext(a.ctx, e, basetypes.OriginASTResolved)
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = a.provider
	a.persistEdgeRow(e)
}

// persistEdgeRow 持久化已更新的边全部属性。内存存储直接操作原对象无需额外处理；
// 磁盘存储的边为分离副本，需调用后端接口同步置信度、标签、元数据等变更。
func (a *applier) persistEdgeRow(e *basetypes.Edge) {
	a.g.PersistEdgeAttributesContext(a.ctx, e)
}

// addASTEdge persists exact source coordinates and call spans without borrowing target positions.
func (a *applier) addASTEdge(from, to string, kind basetypes.EdgeKind, file string, source basetypes.SyntaxFact) *basetypes.Edge {
	e := &basetypes.Edge{
		From:       from,
		To:         to,
		Kind:       kind,
		SourceFile: file,
		Line:       source.StartLine,
		SourceCol:  source.StartCol,
		Origin:     basetypes.OriginASTResolved,
		Meta: map[string]any{
			basetypes.MetaSemanticSource: a.provider,
		},
	}
	if kind == basetypes.EdgeCalls {
		if span, ok := basetypes.CallSourceSpanMetadata(source); ok {
			e.Meta[basetypes.MetaCallSourceSpan] = span
		}
		basetypes.EnsureCallSiteIdentity(e)
	}
	a.g.AddEdgeContext(a.ctx, e)
	return e
}

// claimable 判断当前边是否允许重定向目标节点：
// 未解析占位、外部依赖占位边可直接覆盖；已解析边仅当现有来源可信度低于AST等级时允许替换。
func (a *applier) claimable(e *basetypes.Edge) bool {
	if isStubTarget(e) {
		return true
	}
	return basetypes.OriginScore(effectiveOrigin(e)) < basetypes.OriginScore(basetypes.OriginASTResolved)
}

// effectiveOrigin 获取边真实来源等级，兼容旧版无Origin字段的历史数据，从元数据自动回填默认来源类型。
func effectiveOrigin(e *basetypes.Edge) string {
	if e.Origin != "" {
		return e.Origin
	}
	return basetypes.OriginForEdgeEvidence(e.Kind, 0)
}

// isStubTarget 判断目标ID是否为占位节点：包含未解析标记、外部来源的均视为占位。
func isStubTarget(edge *basetypes.Edge) bool {
	if edge == nil {
		return false
	}
	if basetypes.IsUnresolvedTarget(edge.To) {
		return true
	}
	return basetypes.IsExternalEdge(edge)
}

// trailingNameMatches 检查目标 ID 的最后一个名称部分是否与 name 相等。
// 依次尝试：Name 字段、PkgName 末段（import-based stub）、QualName 末段、旧格式回退。
func trailingNameMatches(to, name string) bool {
	if name == "" {
		return false
	}
	info := pathmatch.NodeInfoFromID(to, basetypes.ModuleUnknown)
	return info.TrailingName() == name
}
