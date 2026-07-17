package scip

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/langmeta/decl"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/scipclient"
)

// extractSymbolName 从 SCIP 完整符号标识字符串中提取简短符号名。
// 支持所有语言的 SCIP URI 格式：scip-go、scip-python、scip-typescript 等。
func extractSymbolName(symbol string) string {
	parts := strings.Fields(symbol)
	if len(parts) == 0 {
		return ""
	}
	last := parts[len(parts)-1]
	last = strings.TrimRight(last, "().")
	if idx := strings.LastIndex(last, "/"); idx >= 0 {
		last = last[idx+1:]
	}
	if idx := strings.LastIndex(last, "."); idx >= 0 {
		last = last[idx+1:]
	}
	if idx := strings.LastIndex(last, "#"); idx >= 0 {
		last = last[idx+1:]
	}
	return last
}

// extractTypeFromDocs 从 SCIP 符号注释文本中提取类型签名信息。
// 支持多语言声明前缀：Go（func/type/var/const）、Python（def/class）、
// TypeScript（function/const/let/class/interface）、Java/C#（public/private/protected）。
func extractTypeFromDocs(docs []string) string {
	for _, doc := range docs {
		lines := strings.SplitN(doc, "\n", 2)
		if len(lines) > 0 {
			line := strings.TrimSpace(lines[0])
			if decl.IsTypeDeclLine(line) {
				return line
			}
			if !strings.Contains(line, " ") && len(line) > 0 && len(line) < 100 {
				return line
			}
		}
	}
	return ""
}

// findContainingNode 查找当前文件内包含指定行号、范围最小（最内层）的代码节点。
func findContainingNode(g memstore.Store, filePath string, line int) *basetypes.Node {
	nodes := g.GetFileNodes(filePath)
	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		if n.StartLine <= line && line <= n.EndLine {
			size := n.EndLine - n.StartLine
			if size < bestSize {
				best = n
				bestSize = size
			}
		}
	}
	return best
}

// inferEdgeKind 根据引用源节点和目标定义节点的类型，推断语义关系边类型。
func inferEdgeKind(from, to *basetypes.Node) basetypes.EdgeKind {
	if to == nil {
		return ""
	}
	switch to.Kind {
	case basetypes.KindFunction, basetypes.KindMethod:
		return basetypes.EdgeCalls
	case basetypes.KindType, basetypes.KindInterface:
		return basetypes.EdgeReferences
	default:
		return basetypes.EdgeReferences
	}
}

// inferEdgeKindFromRoles 根据 SCIP SymbolRoles 和目标节点类型推断边类型。
// 优先使用 SymbolRoles 中的精确角色信息，回退到基于节点类型的推断。
func inferEdgeKindFromRoles(from, to *basetypes.Node, symbolRoles int32) basetypes.EdgeKind {
	if to == nil {
		return ""
	}

	if symbolRoles&scipclient.SymbolRole_Call != 0 {
		return basetypes.EdgeCalls
	}

	if symbolRoles&scipclient.SymbolRole_Declaration != 0 {
		switch to.Kind {
		case basetypes.KindFunction, basetypes.KindMethod:
			return basetypes.EdgeCalls
		}
	}

	if symbolRoles&scipclient.SymbolRole_Type != 0 {
		return basetypes.EdgeReferences
	}

	if symbolRoles&scipclient.SymbolRole_Implementation != 0 {
		return basetypes.EdgeImplements
	}

	if symbolRoles&scipclient.SymbolRole_Parameter != 0 {
		return basetypes.EdgeParamOf
	}

	if symbolRoles&scipclient.SymbolRole_Receiver != 0 {
		return basetypes.EdgeMemberOf
	}

	if symbolRoles&scipclient.SymbolRole_Reference != 0 {
		return basetypes.EdgeReferences
	}

	return inferEdgeKind(from, to)
}

// expectedDefinitionKinds 根据 SCIP 符号文本推断定义节点可能的类型，
// 用于阶段1构建 symbol -> node 映射时避免把函数/方法解析到参数或局部变量节点。
func expectedDefinitionKinds(symbol string) []basetypes.NodeKind {
	trimmed := strings.TrimSpace(symbol)
	if trimmed == "" {
		return nil
	}
	if strings.HasSuffix(trimmed, "().") || strings.HasSuffix(trimmed, "()") {
		parts := strings.Fields(trimmed)
		last := parts[len(parts)-1]
		last = strings.TrimRight(last, ".")
		if strings.Count(last, ".") >= 1 {
			return []basetypes.NodeKind{basetypes.KindMethod, basetypes.KindFunction}
		}
		return []basetypes.NodeKind{basetypes.KindFunction, basetypes.KindMethod}
	}
	return []basetypes.NodeKind{basetypes.KindType, basetypes.KindInterface, basetypes.KindVariable, basetypes.KindConstant, basetypes.KindField}
}

// matchNodeByNameAndKinds 在指定文件内按符号短名和候选类型匹配节点。
func matchNodeByNameAndKinds(g memstore.Store, name, filePath string, kinds []basetypes.NodeKind) *basetypes.Node {
	nodes := g.GetFileNodes(filePath)
	for _, n := range nodes {
		if n.Name != name {
			continue
		}
		if !enrich.IsExpectedKind(n.Kind, kinds) {
			continue
		}
		return n
	}
	return nil
}

// claimSCIPEdge 优先认领由 parser / resolver 预先生成的边，避免 SCIP 重复新增。
// 先按精确 kind 匹配，其次按相同行的任意同目标边匹配，命中后统一升级为 EXTRACTED。
func claimSCIPEdge(g memstore.Store, fromID, toID string, line int, provider string) *basetypes.Edge {
	if existing := claimSCIPEdgeByKinds(g, fromID, toID, line, provider, []basetypes.EdgeKind{
		basetypes.EdgeCalls,
		basetypes.EdgeReferences,
		basetypes.EdgeImplements,
		basetypes.EdgeParamOf,
		basetypes.EdgeMemberOf,
	}); existing != nil {
		return existing
	}
	return nil
}

// claimSCIPEdgeByKinds 根据候选边类型集合认领边。
// 采用“候选收集 + 打分 + 唯一最高分确认”的策略：
// 1. 精确匹配直接返回；
// 2. 其余候选按行号、目标名称、边类型和节点类别打分；
// 3. 仅当存在唯一最高分候选时才确认，否则返回 nil 交由调用方新增边。
func claimSCIPEdgeByKinds(g memstore.Store, fromID, toID string, line int, provider string, kinds []basetypes.EdgeKind) *basetypes.Edge {
	resolvedSymbol := extractNodeIDSymbol(toID)
	targetKind := nodeKindFromID(g, toID)
	var best *basetypes.Edge
	bestScore := 0
	bestCount := 0

	for _, edge := range g.GetOutEdges(fromID) {
		if len(kinds) > 0 && !edgeKindAllowed(edge.Kind, kinds) {
			continue
		}

		score := scoreSCIPEdgeCandidate(g, edge, toID, line, resolvedSymbol, targetKind)
		if score == 0 {
			continue
		}
		if score > bestScore {
			best = edge
			bestScore = score
			bestCount = 1
			continue
		}
		if score == bestScore {
			bestCount++
		}
	}

	if best == nil || bestScore == 0 || bestCount != 1 {
		return nil
	}

	best.To = toID
	if best.Confidence < 1.0 {
		confirmSCIPEdge(best, provider)
	}
	return best
}

// scoreSCIPEdgeCandidate 对认领候选边进行打分。
// 分数越高代表越可能是与 SCIP 当前关系对应的 parser 预生成边。
func scoreSCIPEdgeCandidate(g memstore.Store, edge *basetypes.Edge, toID string, line int, resolvedSymbol string, targetKind basetypes.NodeKind) int {
	if edge == nil {
		return 0
	}

	if targetKind == basetypes.KindFunction || targetKind == basetypes.KindMethod {
		edgeTargetKind := nodeKindFromID(g, edge.To)
		if !isCallableKind(edgeTargetKind) && !isUnresolvedNodeID(edge.To) {
			return 0
		}
	}

	score := 0
	if edge.To == toID {
		score += 100
	}

	if line > 0 && edge.Line > 0 {
		if edge.Line != line {
			return 0
		}
		score += 50
	}

	existingSymbol := extractNodeIDSymbol(edge.To)
	if existingSymbol == "" || resolvedSymbol == "" {
		return 0
	}
	if !strings.EqualFold(existingSymbol, resolvedSymbol) {
		return 0
	}
	score += 40

	if isUnresolvedNodeID(edge.To) {
		score += 15
	}

	edgeClass := classifyNodeID(edge.To, edge.Source)
	toClass := classifyNodeID(toID, "")
	if edgeClass != "unknown" && toClass != "unknown" && edgeClass == toClass {
		score += 10
	}

	edgeOwner := extractOwnerHint(edge.To)
	toOwner := extractOwnerHint(toID)
	if edgeOwner != "" && toOwner != "" && edgeOwner == toOwner {
		score += 8
	}

	edgeModule := extractModuleHint(edge.To, edge.Source)
	toModule := extractModuleHint(toID, "")
	if edgeModule != "" && toModule != "" && edgeModule == toModule {
		score += 8
	}

	return score
}

// nodeKindFromID 根据节点 ID 读取图中的节点类型；外部符号和 unresolved 符号通过统一格式提取。
func nodeKindFromID(g memstore.Store, nodeID string) basetypes.NodeKind {
	if g != nil {
		if node := g.GetNode(nodeID); node != nil {
			return node.Kind
		}
	}
	// 统一格式：从 NodeKind 字段直接提取
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	if tn.NodeKind != "" {
		return tn.NodeKind
	}
	return ""
}

// isCallableKind 判断目标节点是否为可调用实体。
func isCallableKind(kind basetypes.NodeKind) bool {
	return kind == basetypes.KindFunction || kind == basetypes.KindMethod
}

// extractNodeIDSymbol 从节点 ID 中提取符号名称。
// 统一格式通过 ParseUnifiedNodeID 解析；非统一格式（如 main.go::Foo）通过 :: 分隔提取末段。
func extractNodeIDSymbol(nodeID string) string {
	if tn := basetypes.ParseUnifiedNodeID(nodeID); tn.Name != "" {
		return tn.Name
	}
	if idx := strings.LastIndex(nodeID, "::"); idx >= 0 {
		return nodeID[idx+2:]
	}
	return nodeID
}

// isUnresolvedNodeID 判断节点 ID 是否仍为 unresolved 形式。
func isUnresolvedNodeID(nodeID string) bool {
	return basetypes.IsUnresolvedTarget(nodeID)
}

// classifyNodeID 基于统一格式节点 ID 粗略分类节点类别，用于二次过滤。
func classifyNodeID(nodeID, source string) string {
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	switch tn.NodeKind {
	case basetypes.KindParam, basetypes.KindLocal:
		return "param"
	case basetypes.KindModule:
		return "module"
	case basetypes.KindFunction, basetypes.KindMethod, basetypes.KindType,
		basetypes.KindInterface, basetypes.KindField, basetypes.KindVariable,
		basetypes.KindConstant, basetypes.KindFile:
		return "symbol"
	}
	if source != "" && source != basetypes.SourceLocal {
		return "external"
	}
	return "unknown"
}

// extractOwnerHint 从统一格式节点 ID 中提取所属主体名称，用于方法/成员类场景的二次过滤。
func extractOwnerHint(nodeID string) string {
	return basetypes.ParseUnifiedNodeID(nodeID).TypeName
}

// extractModuleHint 从统一格式节点 ID 中提取外部符号或模块节点中的模块提示信息。
func extractModuleHint(nodeID, source string) string {
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	if tn.PkgName != "" && source != "" && source != basetypes.SourceLocal {
		if tn.Name != "" {
			return tn.PkgName + "::" + tn.Name
		}
		return tn.PkgName
	}
	if tn.NodeKind == basetypes.KindModule && tn.PkgName != "" {
		return tn.PkgName
	}
	return ""
}

// confirmSCIPEdge 将现有边提升为 SCIP 级别高可信边。
func confirmSCIPEdge(edge *basetypes.Edge, provider string) {
	if edge == nil {
		return
	}
	edge.Confidence = 1.0
	edge.ConfidenceLabel = "EXTRACTED"
	edge.Origin = basetypes.OriginLSPResolved
	if edge.Meta == nil {
		edge.Meta = make(map[string]any)
	}
	edge.Meta["semantic_source"] = provider
}

// edgeKindAllowed 判断边类型是否属于候选集合。
func edgeKindAllowed(kind basetypes.EdgeKind, allowed []basetypes.EdgeKind) bool {
	for _, candidate := range allowed {
		if kind == candidate {
			return true
		}
	}
	return false
}

// computeSCIPPathPrefix 查找项目根（通过通用配置文件），
// 计算 SCIP 文档路径相对于 repoRoot 的偏移前缀并返回。
func computeSCIPPathPrefix(repoRoot string) string {
	dir := repoRoot
	for {
		if hasProjectConfig(dir) {
			rel, err := filepath.Rel(dir, repoRoot)
			if err != nil {
				return ""
			}
			if rel == "." {
				return ""
			}
			return filepath.ToSlash(rel) + "/"
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// hasProjectConfig 检查目录中是否存在任意已知的项目配置文件。
func hasProjectConfig(dir string) bool {
	for _, name := range []string{
		"go.mod", "Cargo.toml", "package.json",
		"pyproject.toml", "pom.xml",
		"build.gradle", "build.gradle.kts",
		"Gemfile", "mix.exs",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// normalizeSCIPPath 将 SCIP 文档路径归一化为图节点使用的相对路径。
func normalizeSCIPPath(docPath, prefix string) string {
	path := docPath
	if prefix != "" {
		path = strings.TrimPrefix(path, prefix)
	}
	return filepath.ToSlash(path)
}
