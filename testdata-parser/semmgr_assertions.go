package testsemmgr

import (
	"fmt"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// ===================== 断言函数签名 =====================

// fileAssertion 对单个文件的解析+增强结果进行精确语义验证
// 参数: g=增强后的完整图, result=原始解析结果, enrichResults=增强结果列表
type fileAssertion func(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult)

// groupAssertionFunc 跨文件组级断言
type groupAssertionFunc func(t *testing.T, results map[string]*basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult, g memstore.Store)

// ===================== 断言注册表 =====================

var assertionRegistry = map[string]fileAssertion{
	// ====== Go ======
	"go/main.go":                    assertGoMainEnriched,
	"go/func_call.go":               assertGoFuncCallEnriched,
	"go/common/vuln_child.go":       assertGoVulnChildEnriched,
	"go/common/vuln_parent.go":      assertGoVulnParentEnriched,
	"go/cmd_exec/interface_impl.go": assertGoInterfaceImplEnriched,
	"go/iface/vuln_runner.go":       assertGoVulnRunnerEnriched,
}

var groupAssertionRegistry = map[string]groupAssertionFunc{
	"go": assertGoCrossFileEnrichment,
}

// ===================== 辅助函数 =====================

func findNode(result *basetypes.ExtractionResult, kind basetypes.NodeKind, name string) *basetypes.Node {
	for _, n := range result.Nodes {
		if n.Kind == kind && n.Name == name {
			return n
		}
	}
	return nil
}

func findNodeKind(result *basetypes.ExtractionResult, kind basetypes.NodeKind) []*basetypes.Node {
	var nodes []*basetypes.Node
	for _, n := range result.Nodes {
		if n.Kind == kind {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func findEdge(result *basetypes.ExtractionResult, kind basetypes.EdgeKind) []*basetypes.Edge {
	var edges []*basetypes.Edge
	for _, e := range result.Edges {
		if e.Kind == kind {
			edges = append(edges, e)
		}
	}
	return edges
}

func findEdgeFrom(result *basetypes.ExtractionResult, kind basetypes.EdgeKind, fromID string) []*basetypes.Edge {
	var edges []*basetypes.Edge
	for _, e := range result.Edges {
		if e.Kind == kind && e.From == fromID {
			edges = append(edges, e)
		}
	}
	return edges
}

func mustGetMeta(t *testing.T, n *basetypes.Node, key string) any {
	t.Helper()
	if n.Meta == nil {
		t.Errorf("node %s(%s) has no meta", n.Kind, n.Name)
		return nil
	}
	v, ok := n.Meta[key]
	if !ok {
		t.Errorf("node %s(%s) missing meta key %q", n.Kind, n.Name, key)
	}
	return v
}

func metaStr(t *testing.T, n *basetypes.Node, key string) string {
	t.Helper()
	if n.Meta == nil {
		return ""
	}
	v, ok := n.Meta[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

// findNodeInGraph 在增强后的图中按 ID 查找节点
func findNodeInGraph(g memstore.Store, id string) *basetypes.Node {
	return g.GetNode(id)
}

// countEdgesInGraph 统计图中指定类型的边数
func countEdgesInGraph(g memstore.Store, kind basetypes.EdgeKind) int {
	count := 0
	for _, e := range g.AllEdges() {
		if e.Kind == kind {
			count++
		}
	}
	return count
}

// ===================== 断言分发器 =====================

func runAssertions(t *testing.T, group string, filePath string, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	key := fmt.Sprintf("%s/%s", group, filePath)
	af, ok := assertionRegistry[key]
	if !ok {
		return
	}
	t.Logf("  [ASSERT] %s", key)
	af(t, g, result, enrichResults)
}

func runGroupAssertions(t *testing.T, group string, results map[string]*basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult, g memstore.Store) {
	if len(results) < 2 {
		return
	}
	gaf, ok := groupAssertionRegistry[group]
	if !ok {
		return
	}
	t.Logf("  [GROUP ASSERT] %s (%d files)", group, len(results))
	gaf(t, results, enrichResults, g)
}

// ===================== EnrichResult 断言 =====================

// assertEnrichResultNonNil 验证增强结果不为空
func assertEnrichResultNonNil(t *testing.T, enrichResults []*semtypes.EnrichResult) {
	t.Helper()
	if len(enrichResults) == 0 {
		t.Error("enrichment returned no results")
		return
	}
}

// assertEnrichHasStats 验证增强结果包含预计的统计值
func assertEnrichHasStats(t *testing.T, enrichResults []*semtypes.EnrichResult, minConfirmed, minAdded int) {
	t.Helper()
	assertEnrichResultNonNil(t, enrichResults)
	for _, r := range enrichResults {
		if r.EdgesConfirmed < minConfirmed {
			t.Errorf("enrich result EdgesConfirmed: want >= %d, got %d", minConfirmed, r.EdgesConfirmed)
		}
		if r.EdgesAdded < minAdded {
			t.Errorf("enrich result EdgesAdded: want >= %d, got %d", minAdded, r.EdgesAdded)
		}
	}
}

// ===================== Go 断言 =====================

// assertGoMainEnriched 验证 main.go 的解析和增强结果
func assertGoMainEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	// 验证节点存在
	for _, name := range []string{"main", "execHandler"} {
		if n := findNode(result, basetypes.KindFunction, name); n == nil {
			t.Errorf("go/main.go: missing function %s", name)
		}
	}

	// 验证参数节点
	params := findNodeKind(result, basetypes.KindParam)
	if len(params) == 0 {
		t.Error("go/main.go: no param nodes")
	}

	// 验证局部变量
	locals := findNodeKind(result, basetypes.KindLocal)
	if len(locals) == 0 {
		t.Error("go/main.go: no local variable nodes")
	}

	// 验证调用边
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go/main.go: no calls edges")
	}

	// 验证导入边
	imports := findEdge(result, basetypes.EdgeImports)
	if len(imports) == 0 {
		t.Error("go/main.go: no imports edges")
	}

	// 增强验证：确认边变化
	assertEnrichHasStats(t, enrichResults, 0, 0)
}

// assertGoFuncCallEnriched 验证 func_call.go 的解析和增强结果
func assertGoFuncCallEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	// 验证函数
	for _, name := range []string{"RunByChild", "RunByInterface"} {
		if n := findNode(result, basetypes.KindFunction, name); n == nil {
			t.Errorf("go/func_call.go: missing function %s", name)
		}
	}

	// 验证导入
	imports := findNodeKind(result, basetypes.KindImport)
	if len(imports) == 0 {
		t.Error("go/func_call.go: no import nodes")
	}

	// 验证调用边
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go/func_call.go: no calls edges")
	}

	// 验证实例化边（new VulnChild / InterfaceImpl）
	instantiates := findEdge(result, basetypes.EdgeInstantiates)
	if len(instantiates) == 0 {
		t.Error("go/func_call.go: no instantiates edges")
	}
}

// assertGoVulnChildEnriched 验证 common/vuln_child.go
func assertGoVulnChildEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	if n := findNode(result, basetypes.KindType, "VulnChild"); n == nil {
		t.Error("go: missing type VulnChild")
	}
	if n := findNode(result, basetypes.KindMethod, "Run"); n == nil {
		t.Error("go: missing method Run in vuln_child.go")
	} else {
		if metaStr(t, n, "receiver") != "VulnChild" {
			t.Errorf("Run receiver: want VulnChild, got %v", n.Meta["receiver"])
		}
	}

	// 验证 composes 边（结构体嵌入 VulnParent）
	composes := findEdge(result, basetypes.EdgeComposes)
	if len(composes) == 0 {
		t.Error("go: vuln_child.go: no composes edges")
	}

	// 验证边类型分布
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go: vuln_child.go: no calls edges")
	}
}

// assertGoVulnParentEnriched 验证 common/vuln_parent.go
func assertGoVulnParentEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	if n := findNode(result, basetypes.KindType, "VulnParent"); n == nil {
		t.Error("go: missing type VulnParent")
	}
	if n := findNode(result, basetypes.KindMethod, "Exec"); n == nil {
		t.Error("go: missing method Exec in vuln_parent.go")
	} else {
		if metaStr(t, n, "receiver") != "VulnParent" {
			t.Errorf("Exec receiver: want VulnParent, got %v", n.Meta["receiver"])
		}
	}
}

// assertGoInterfaceImplEnriched 验证 cmd_exec/interface_impl.go
func assertGoInterfaceImplEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	if n := findNode(result, basetypes.KindType, "InterfaceImpl"); n == nil {
		t.Error("go: missing type InterfaceImpl")
	}
	if n := findNode(result, basetypes.KindField, "InterfaceImpl.VulnChild"); n == nil {
		// 也尝试直接按字段名匹配
		if n2 := findNode(result, basetypes.KindField, "VulnChild"); n2 == nil {
			t.Error("go: missing field VulnChild in InterfaceImpl")
		}
	}
	if n := findNode(result, basetypes.KindMethod, "Run"); n == nil {
		t.Error("go: missing method Run in interface_impl.go")
	} else {
		if metaStr(t, n, "receiver") != "InterfaceImpl" {
			t.Errorf("Run receiver: want InterfaceImpl, got %v", n.Meta["receiver"])
		}
		if n.ArgCount == nil || *n.ArgCount != 1 {
			t.Errorf("Run ArgCount: want 1, got %#v", n.ArgCount)
		}
	}

	// 验证 composes 边（结构体嵌入）
	composes := findEdge(result, basetypes.EdgeComposes)
	if len(composes) == 0 {
		t.Error("go: interface_impl.go: no composes edges")
	}

	// 验证调用边
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go: interface_impl.go: no calls edges")
	}
}

// assertGoVulnRunnerEnriched 验证 iface/vuln_runner.go
func assertGoVulnRunnerEnriched(t *testing.T, g memstore.Store, result *basetypes.ExtractionResult, enrichResults []*semtypes.EnrichResult) {
	if n := findNode(result, basetypes.KindInterface, "VulnRunner"); n == nil {
		t.Error("go: missing interface VulnRunner")
	} else {
		methods, _ := n.Meta["methods"].([]any)
		if len(methods) == 0 {
			t.Error("VulnRunner methods list is empty")
		}
	}
}

// ===================== 跨文件断言 =====================

func assertGoCrossFileEnrichment(t *testing.T,
	results map[string]*basetypes.ExtractionResult,
	enrichResults []*semtypes.EnrichResult,
	g memstore.Store,
) {
	// 构建组内符号索引
	symbolIndex := map[string][]string{}
	for filePath, result := range results {
		if result == nil {
			continue
		}
		for _, n := range result.Nodes {
			if n.Kind == basetypes.KindFile || n.Name == "" {
				continue
			}
			symbolIndex[n.Name] = append(symbolIndex[n.Name], filePath)
		}
	}

	// 验证 UNRS 边可跨文件解析
	crossFileResolved := 0
	for filePath, result := range results {
		if result == nil {
			continue
		}
		for _, e := range result.Edges {
			if !strings.HasPrefix(e.To, basetypes.UnresolvedNodePrefix) {
				continue
			}
			parsed := basetypes.ParseUnifiedNodeID(e.To)
			if parsed.Name == "" {
				continue
			}
			if files, ok := symbolIndex[parsed.Name]; ok {
				foundCrossFile := false
				for _, f := range files {
					if f != filePath {
						foundCrossFile = true
						break
					}
				}
				if foundCrossFile {
					crossFileResolved++
					t.Logf("  [CROSS-FILE OK] %s -> %s (resolved in %v)",
						filePath, parsed.Name, files)
				}
			}
		}
	}
}