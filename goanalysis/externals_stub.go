package goanalysis

import (
	"go/types"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// claimAndUpgradeStub 查找从 callerID 到外部符号 stub 目标边的已有边，将其重写为指向真实外部节点。
//
// 两轮匹配：
//  1. 精确 stub 字符串查找（如 std::fmt::Println → ext::go:fmt::Println）
//  2. 模糊行号和名称匹配（如 UNRS::*.Write → ext::go:os::File.Write）
//
// 返回被重写的边，未找到则返回 nil。
func (e *externalsAttribution) claimAndUpgradeStub(callerID string, importPath string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if edge := e.claimByExactStub(callerID, importPath, obj, newTarget); edge != nil {
		return edge
	}
	if edge := e.claimByLineAndName(callerID, obj, newTarget, line); edge != nil {
		return edge
	}
	return nil
}

// claimByExactStub 处理标准的 resolver 格式 stub 目标。
func (e *externalsAttribution) claimByExactStub(callerID string, importPath string, obj types.Object, newTarget string) *basetypes.Edge {
	candidates := stubEdgeTargets(e.repoPrefix, importPath, obj)
	for _, target := range candidates {
		edge := enrich.FindEdgeByTarget(e.g, callerID, target)
		if edge == nil {
			continue
		}
		oldTo := edge.To
		edge.To = newTarget
		e.g.ReindexEdge(edge, oldTo)
		enrich.ConfirmEdge(edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// claimByLineAndName 扫描 caller 在指定行号的出边，模糊匹配目标名称。
func (e *externalsAttribution) claimByLineAndName(callerID string, obj types.Object, newTarget string, line int) *basetypes.Edge {
	if line <= 0 {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	expected := wantedEdgeKind(obj)
	for _, edge := range e.g.GetOutEdges(callerID) {
		if edge.Line != line {
			continue
		}
		if expected != "" && edge.Kind != expected {
			continue
		}
		if !isStubTarget(edge.To, edge.Source) {
			continue
		}
		if !stubTargetTrailingNameMatches(edge.To, name) {
			continue
		}
		oldTo := edge.To
		edge.To = newTarget
		e.g.ReindexEdge(edge, oldTo)
		enrich.ConfirmEdge(edge, e.provider)
		e.edgesUpgraded++
		return edge
	}
	return nil
}

// wantedEdgeKind 返回 goanalysis 为 obj 类型生成的 EdgeKind，用于限定模糊匹配范围。
func wantedEdgeKind(obj types.Object) basetypes.EdgeKind {
	if obj == nil {
		return ""
	}
	switch obj.(type) {
	case *types.Func:
		return basetypes.EdgeCalls
	case *types.TypeName, *types.Var, *types.Const:
		return basetypes.EdgeReferences
	}
	return ""
}

// isStubTarget 判断目标ID是否为 resolver 写入的 stub 字符串。
func isStubTarget(to, source string) bool {
	return basetypes.IsUnresolvedTarget(to) ||
		basetypes.IsStdlibSource(source) ||
		basetypes.IsExternalSource(source)
}

// stubTargetTrailingNameMatches 判断 stub 目标的尾部名称是否等于 name。
// 统一格式时通过 ParseUnifiedNodeID 提取 Name 字段。
func stubTargetTrailingNameMatches(to, name string) bool {
	tn := basetypes.ParseUnifiedNodeID(to)
	if tn.Name != "" {
		return strings.TrimPrefix(tn.Name, "*.") == name
	}
	// TODO: 优化移除 — 旧版裸格式回退，待全部迁移为统一 ToNode 格式后删除
	if idx := strings.LastIndex(to, "::"); idx >= 0 {
		trailing := to[idx+2:]
		return strings.TrimPrefix(trailing, "*.") == name
	}
	return strings.TrimPrefix(to, "*.") == name
}

// stubEdgeTargets 枚举 resolver 可能为外部对象写入的所有 stub 字符串。
func stubEdgeTargets(repoPrefix, importPath string, obj types.Object) []string {
	if obj == nil {
		return nil
	}
	name := obj.Name()
	if name == "" {
		return nil
	}
	return []string{
		basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: name, PkgName: importPath, IsResolved: true}.ToNodeID(),
	}
}
