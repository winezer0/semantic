package enrich

import (
	"github.com/winezer0/codeindex/graph/graph_store"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
)

// ConfirmEdge 将一条关联边的置信度提升至已提取等级，并记录生成该边的语义数据源。
// 来源标记会设为LSP级别（接口实现类关联标记为 lsp_dispatch，其余关联统一标记 lsp_resolved）。
// 只有编译器/类型系统类语义服务才会调用 ConfirmEdge。
func ConfirmEdge(e *basetypes.Edge, provider string) {
	applyEdgeConfirmation(e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStore 将关联边升级为高可信语义边，并通过存储后端持久化可变属性。
func ConfirmEdgeInStore(g memstore.Store, e *basetypes.Edge, provider string) {
	if e == nil {
		return
	}
	ConfirmEdgeInStoreWithOrigin(g, e, provider, originForSemanticKind(e.Kind))
}

// ConfirmEdgeInStoreWithOrigin 将关联边升级为指定来源的高可信语义边，并持久化可变属性。
func ConfirmEdgeInStoreWithOrigin(g memstore.Store, e *basetypes.Edge, provider, origin string) {
	if e == nil {
		return
	}
	if origin == "" {
		origin = originForSemanticKind(e.Kind)
	}
	if g != nil {
		g.SetEdgeProvenance(e, origin)
		applyStructuredTargetSource(g, e)
	}
	applyEdgeConfirmation(e, provider, origin)
	if g == nil {
		return
	}
	if persister, ok := g.(graph_store.EdgePersister); ok {
		persister.PersistEdgeAttributes(e)
	}
}

// applyEdgeConfirmation 设置边确认属性；调用方负责按需持久化存储后端。
func applyEdgeConfirmation(e *basetypes.Edge, provider, origin string) {
	if e == nil {
		return
	}
	e.Confidence = 1.0
	e.ConfidenceLabel = basetypes.ConfLabelExtracted
	e.Origin = origin
	if e.Meta == nil {
		e.Meta = make(map[string]any)
	}
	e.Meta[basetypes.MetaSemanticSource] = provider
}

// RefuteEdge 从代码关系图中移除一条误判的关联边
// 若边成功移除则返回 true
func RefuteEdge(g memstore.Store, e *basetypes.Edge) bool {
	return g.RemoveEdge(e.From, e.To, e.Kind)
}

// AddSemanticEdge 新增一条经语义分析识别出的代码关联边。
// 来源标识统一标记为LSP可信等级（详情见 ConfirmEdge 函数）。
// 如果目标为 UNRS 占位符,拒绝创建边并返回 nil,避免 UNRS 泄漏。
func AddSemanticEdge(g memstore.Store, from, to string, kind basetypes.EdgeKind, filePath string, line int, provider string) *basetypes.Edge {
	if from == "" || basetypes.IsUnresolvedTarget(to) {
		return nil
	}
	e := &basetypes.Edge{
		From:            from,
		To:              to,
		Kind:            kind,
		SourceFile:      filePath,
		Line:            line,
		Confidence:      1.0,                          // 置信度满分，代表完全可信
		ConfidenceLabel: basetypes.ConfLabelExtracted, // 置信标签：由语义工具精准提取
		Origin:          originForSemanticKind(kind),  // 根据关系类型分配LSP来源标识
		Meta: map[string]any{
			basetypes.MetaSemanticSource: provider,
		},
	}
	applyStructuredTargetSource(g, e)
	g.AddEdge(e)
	return e
}

// applyStructuredTargetSource 将目标节点来源复制到边的结构化来源字段。
func applyStructuredTargetSource(g memstore.Store, edge *basetypes.Edge) {
	if g == nil || edge == nil {
		return
	}
	target := g.GetNode(edge.To)
	if target != nil {
		edge.Source = target.Source
	}
}

// originForSemanticKind 根据关联关系类型映射对应的LSP可信层级标识
// 接口与实现的匹配属于分发解析关系（相比普通直接引用多一层间接寻址），标记为 lsp_dispatch；
// 普通直接符号引用标记为 lsp_resolved。
// 方法重写属于方法级分发，与接口实现归为同一层级。
func originForSemanticKind(kind basetypes.EdgeKind) string {
	if kind == basetypes.EdgeImplements || kind == basetypes.EdgeOverrides {
		return basetypes.OriginLSPDispatch
	}
	return basetypes.OriginLSPResolved
}

// EnrichNodeMeta 为代码节点补充语义类型元数据
func EnrichNodeMeta(n *basetypes.Node, key string, value any, provider string) {
	if n.Meta == nil {
		n.Meta = make(map[string]any)
	}
	n.Meta[key] = value
	n.Meta[basetypes.MetaSemanticSource] = provider
}

// FindMatchingEdge 查找两个节点之间指定关系类型的已存在关联边
func FindMatchingEdge(g memstore.Store, from, to string, kind basetypes.EdgeKind) *basetypes.Edge {
	edges := g.GetOutEdges(from)
	for _, e := range edges {
		if e.To == to && e.Kind == kind {
			return e
		}
	}
	return nil
}

// FindEdgeByTarget 查找从指定起点指向目标节点的任意类型关联边（不区分关系类型）
func FindEdgeByTarget(g memstore.Store, from, to string) *basetypes.Edge {
	edges := g.GetOutEdges(from)
	for _, e := range edges {
		if e.To == to {
			return e
		}
	}
	return nil
}

// NodesByLanguage 筛选并返回代码图中所有属于指定编程语言的节点
func NodesByLanguage(g memstore.Store, language string) []*basetypes.Node {
	var result []*basetypes.Node
	for _, n := range g.AllNodes() {
		if n.Language == language {
			result = append(result, n)
		}
	}
	return result
}

// EdgesByLanguage 返回所有起点节点属于指定编程语言的关联边
func EdgesByLanguage(g memstore.Store, language string) []*basetypes.Edge {
	var result []*basetypes.Edge
	for _, e := range g.AllEdges() {
		fromNode := g.GetNode(e.From)
		if fromNode != nil && fromNode.Language == language {
			result = append(result, e)
		}
	}
	return result
}
