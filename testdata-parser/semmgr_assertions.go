package testsemmgr

import (
	"fmt"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// ===================== 真实 Manager 适配 =====================

// NewRealManager 创建可用于测试的真实 semmgr.Manager
func NewRealManager(cfg semtypes.Config, logger *zap.Logger) *semmgr.Manager {
	if logger == nil {
		logger = zap.NewNop()
	}
	return semmgr.NewManager(cfg, logger)
}

// ===================== 断言注册表 =====================

var assertionRegistry = map[string]func(t *testing.T, result *basetypes.ExtractionResult){
	"go/main.go":                    assertGoMain,
	"go/func_call.go":               assertGoFuncCall,
	"go/negative_test.go":           assertGoNegativeTest,
	"go/common/vuln_child.go":       assertGoVulnChild,
	"go/common/vuln_parent.go":      assertGoVulnParent,
	"go/cmd_exec/interface_impl.go": assertGoInterfaceImpl,
	"go/iface/vuln_runner.go":       assertGoVulnRunner,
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

// ===================== 断言分发器 =====================

func runAssertions(t *testing.T, group string, filePath string, result *basetypes.ExtractionResult) {
	key := fmt.Sprintf("%s/%s", group, filePath)
	af, ok := assertionRegistry[key]
	if !ok {
		return
	}
	t.Logf("  [ASSERT] %s", key)
	af(t, result)
}

// ===================== Go 断言 =====================

func assertGoMain(t *testing.T, result *basetypes.ExtractionResult) {
	for _, name := range []string{"main", "execHandler"} {
		if n := findNode(result, basetypes.KindFunction, name); n == nil {
			t.Errorf("go/main.go: missing function %s", name)
		}
	}
	params := findNodeKind(result, basetypes.KindParam)
	if len(params) == 0 {
		t.Error("go/main.go: no param nodes")
	}
	locals := findNodeKind(result, basetypes.KindLocal)
	if len(locals) == 0 {
		t.Error("go/main.go: no local variable nodes")
	}
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go/main.go: no calls edges")
	}
	imports := findEdge(result, basetypes.EdgeImports)
	if len(imports) == 0 {
		t.Error("go/main.go: no imports edges")
	}
}

func assertGoFuncCall(t *testing.T, result *basetypes.ExtractionResult) {
	for _, name := range []string{"RunByChild", "RunByInterface"} {
		if n := findNode(result, basetypes.KindFunction, name); n == nil {
			t.Errorf("go/func_call.go: missing function %s", name)
		}
	}
	imports := findNodeKind(result, basetypes.KindImport)
	if len(imports) == 0 {
		t.Error("go/func_call.go: no import nodes")
	}
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go/func_call.go: no calls edges")
	}
	instantiates := findEdge(result, basetypes.EdgeInstantiates)
	if len(instantiates) == 0 {
		t.Error("go/func_call.go: no instantiates edges")
	}
}

func assertGoNegativeTest(t *testing.T, result *basetypes.ExtractionResult) {
	for _, n := range result.Nodes {
		if n.Kind == basetypes.KindFunction && n.Name == "hiddenFunc" {
			t.Fatal("hiddenFunc from string literal should NOT be extracted")
		}
		if n.Kind == basetypes.KindFunction && n.Name == "commentFunc" {
			t.Fatal("commentFunc from comment should NOT be extracted")
		}
		if n.Kind == basetypes.KindType && n.Name == "CommentType" {
			t.Fatal("CommentType from comment should NOT be extracted")
		}
	}
	found := false
	for _, n := range result.Nodes {
		if n.Kind == basetypes.KindFunction && n.Name == "realFunc" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected realFunc to be extracted")
	}
}

func assertGoVulnChild(t *testing.T, result *basetypes.ExtractionResult) {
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
	composes := findEdge(result, basetypes.EdgeComposes)
	if len(composes) == 0 {
		t.Error("go: vuln_child.go: no composes edges")
	}
}

func assertGoVulnParent(t *testing.T, result *basetypes.ExtractionResult) {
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

func assertGoInterfaceImpl(t *testing.T, result *basetypes.ExtractionResult) {
	if n := findNode(result, basetypes.KindType, "InterfaceImpl"); n == nil {
		t.Error("go: missing type InterfaceImpl")
	}
	if n := findNode(result, basetypes.KindMethod, "Run"); n == nil {
		t.Error("go: missing method Run in interface_impl.go")
	} else {
		if metaStr(t, n, "receiver") != "InterfaceImpl" {
			t.Errorf("Run receiver: want InterfaceImpl, got %v", n.Meta["receiver"])
		}
	}
	composes := findEdge(result, basetypes.EdgeComposes)
	if len(composes) == 0 {
		t.Error("go: interface_impl.go: no composes edges")
	}
	calls := findEdge(result, basetypes.EdgeCalls)
	if len(calls) == 0 {
		t.Error("go: interface_impl.go: no calls edges")
	}
}

func assertGoVulnRunner(t *testing.T, result *basetypes.ExtractionResult) {
	if n := findNode(result, basetypes.KindInterface, "VulnRunner"); n == nil {
		t.Error("go: missing interface VulnRunner")
	} else {
		t.Logf("  VulnRunner found, meta keys: %v", func() []string {
			keys := make([]string, 0, len(n.Meta))
			for k := range n.Meta {
				keys = append(keys, k)
			}
			return keys
		}())
	}
}

// ===================== 跨文件验证 =====================

func assertGroupCrossFileResolution(t *testing.T, group string, results map[string]*basetypes.ExtractionResult) {
	if len(results) < 2 {
		return
	}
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
				for _, f := range files {
					if f != filePath {
						crossFileResolved++
						break
					}
				}
			}
		}
	}
	t.Logf("  [CROSS-FILE] %d UNRS edges resolved in group %s", crossFileResolved, group)
}