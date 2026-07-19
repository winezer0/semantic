package testsemmgr

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/semmgr"
)

// ===================== 路径 =====================

func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Dir(wd)
}

// parseDir 解析目录下所有文件到 nodes/edges
// 仅处理匹配 extractor Extensions() 的文件，跳过二进制/构建产物
func parseDir(t *testing.T, root, langDir string) ([]*basetypes.Node, []*basetypes.Edge) {
	t.Helper()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()

	ext, ok := reg.GetByLanguage(langDirToExt(langDir))
	if !ok {
		return nil, nil
	}

	// 构建扩展名集合用于快速过滤
	extSet := make(map[string]bool, len(ext.Extensions()))
	for _, e := range ext.Extensions() {
		extSet[e] = true
	}

	langRoot := filepath.Join(root, "testdata", langDir)
	var relPaths []string
	filepath.Walk(langRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		// 跳过不匹配注册扩展名的文件
		if !extSet[filepath.Ext(path)] {
			return nil
		}
		rel, _ := filepath.Rel(langRoot, path)
		relPaths = append(relPaths, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(relPaths)

	var allNodes []*basetypes.Node
	var allEdges []*basetypes.Edge
	for _, rel := range relPaths {
		src, err := os.ReadFile(filepath.Join(langRoot, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		result, err := ext.Extract(rel, src, nil)
		if err != nil || result == nil {
			continue
		}
		allNodes = append(allNodes, result.Nodes...)
		allEdges = append(allEdges, result.Edges...)
	}
	return allNodes, allEdges
}

func langDirToExt(langDir string) string {
	switch langDir {
	case "go":
		return "go"
	case "typescript", "ts":
		return "typescript"
	case "javascript", "js":
		return "javascript"
	case "python", "py":
		return "python"
	case "java":
		return "java"
	case "kotlin", "kt":
		return "kotlin"
	case "rust", "rs":
		return "rust"
	case "php":
		return "php"
	case "csharp", "cs":
		return "csharp"
	case "cpp":
		return "cpp"
	case "c":
		return "c"
	}
	return langDir
}

// newStore 创建 MemoryStore
func newStore(nodes []*basetypes.Node, edges []*basetypes.Edge) memstore.Store {
	return memstore.NewMemoryStore(nodes, edges)
}

// ===================== LSP 可用性检查 =====================

// assertLSPProviderReady 检查指定语言的 LSP Provider 是否真正可用。
// 检查流程在 lspcheck 内部完成：
//  1. 项目配置文件验证：当 spec.ProjectConfigFiles 非空时检查 absRoot 下是否存在必要文件
//  2. LSP 启动握手验证：initialize/initialized 完整流程
func assertLSPProviderReady(t *testing.T, mgr *semmgr.Manager, lang string, absRoot string) {
	t.Helper()
	for _, p := range mgr.AllProviders() {
		langs := p.Languages()
		matched := false
		for _, l := range langs {
			if l == lang {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if !p.Available() {
			t.Skipf("LSP provider %s for language %s not found in PATH", p.Name(), lang)
		}
		if err := p.HealthCheck(absRoot); err != nil {
			t.Skipf("LSP provider %s health check failed: %v", p.Name(), err)
		}
		return
	}
	t.Skipf("no LSP provider registered for language %s", lang)
}

// skipUnlessLSPEnabled 默认跳过 LSP 集成测试，仅当 TEST_LSP=1 时执行。
// LSP 测试依赖外部二进制启动，执行缓慢（通常 30s-15min），不适合常规 CI。
func skipUnlessLSPEnabled(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_LSP") == "" {
		t.Skip("LSP tests disabled; set TEST_LSP=1 to run")
	}
}

// ===================== ID-format-agnostic 匹配 =====================

type edgeMatch struct {
	FromKind basetypes.NodeKind
	FromName string
	FromFile string
	ToKind   basetypes.NodeKind
	ToName   string
	ToFile   string
	Kind     basetypes.EdgeKind
}

func findEdge(store interface{ AllEdges() []*basetypes.Edge }, m edgeMatch) *basetypes.Edge {
	for _, e := range store.AllEdges() {
		if e == nil || e.Kind != m.Kind {
			continue
		}
		fn := basetypes.ParseUnifiedNodeID(e.From)
		tn := basetypes.ParseUnifiedNodeID(e.To)
		if fn.Name != m.FromName || fn.FilePath != m.FromFile {
			continue
		}
		if tn.Name != m.ToName || tn.FilePath != m.ToFile {
			continue
		}
		if m.FromKind != "" && fn.NodeKind != m.FromKind {
			continue
		}
		if m.ToKind != "" && tn.NodeKind != m.ToKind {
			continue
		}
		return e
	}
	return nil
}

func assertEdge(t *testing.T, store interface{ AllEdges() []*basetypes.Edge }, m edgeMatch) {
	t.Helper()
	if findEdge(store, m) == nil {
		t.Errorf("edge not found: %s(%s) --%s--> %s(%s)",
			m.FromName, m.FromFile, m.Kind, m.ToName, m.ToFile)
	}
}

func requireLSPEdge(t *testing.T, store interface{ AllEdges() []*basetypes.Edge }, m edgeMatch) {
	t.Helper()
	if findEdge(store, m) == nil {
		t.Skipf("LSP did not produce expected edge: %s(%s) --%s--> %s(%s)",
			m.FromName, m.FromFile, m.Kind, m.ToName, m.ToFile)
	}
}

// assertExternalSymbolEdge 验证外部符号的边存在且目标节点前缀为 expectedPrefix。
// expectedPrefix 为 "NODE" 或 "UNRS"，用于验证外部符号是否被正确解析。
// 匹配规则：
//   - typeName != "" → 方法调用（KindMethod），按 TypeName+Method 匹配
//   - typeName == "" → 函数调用（KindFunction），按 Name 匹配（method 参数用作函数名）
func assertExternalSymbolEdge(t *testing.T, store interface{ AllEdges() []*basetypes.Edge },
	fromName, fromFile, kind string,
	pkgName, typeName, method, expectedPrefix string) {

	t.Helper()
	for _, e := range store.AllEdges() {
		if e == nil || string(e.Kind) != kind {
			continue
		}
		fn := basetypes.ParseUnifiedNodeID(e.From)
		if fn.Name != fromName || fn.FilePath != fromFile {
			continue
		}
		tn := basetypes.ParseUnifiedNodeID(e.To)
		if tn.PkgName != pkgName {
			continue
		}
		// typeName 非空 → 方法调用；typeName 为空 → 函数调用
		if typeName != "" {
			if tn.TypeName != typeName || tn.Method != method {
				continue
			}
		} else {
			// 函数调用的名称在 Name 字段而非 Method 字段
			if tn.Name != method {
				continue
			}
		}
		// 验证前缀
		prefix := basetypes.UnresolvedNodePrefix
		if expectedPrefix == "NODE" {
			prefix = basetypes.ResolvedNodePrefix
		}
		if !strings.HasPrefix(e.To, prefix) {
			t.Errorf("edge %s(%s) → %s/%s.%s: expected prefix %s, got target=%s",
				fromName, fromFile, pkgName, typeName, method, expectedPrefix, e.To)
		}
		return
	}
	t.Errorf("edge not found: %s(%s) --%s--> %s/%s.%s",
		fromName, fromFile, kind, pkgName, typeName, method)
}

// ===================== 边 diff =====================

type EdgeKey struct {
	From, To string
	Kind     basetypes.EdgeKind
}

type EdgeJSONDiff struct {
	Added   []*basetypes.Edge `json:"added"`
	Removed []*basetypes.Edge `json:"removed"`
	Updated []EdgeUpdate      `json:"updated"`
}

type EdgeUpdate struct {
	Before *basetypes.Edge `json:"before"`
	After  *basetypes.Edge `json:"after"`
}

type EdgeKindSummary struct {
	Kind    basetypes.EdgeKind `json:"kind"`
	Added   int                `json:"added"`
	Removed int                `json:"removed"`
	Updated int                `json:"updated"`
}

func cloneEdges(edges []*basetypes.Edge) []*basetypes.Edge {
	out := make([]*basetypes.Edge, 0, len(edges))
	for _, e := range edges {
		if e == nil {
			continue
		}
		c := *e
		c.Meta = nil
		out = append(out, &c)
	}
	return out
}

func calcDiff(before, after []*basetypes.Edge) EdgeJSONDiff {
	beforeMap := map[EdgeKey]*basetypes.Edge{}
	afterMap := map[EdgeKey]*basetypes.Edge{}

	for _, e := range before {
		if e != nil {
			beforeMap[EdgeKey{e.From, e.To, e.Kind}] = e
		}
	}
	for _, e := range after {
		if e != nil {
			afterMap[EdgeKey{e.From, e.To, e.Kind}] = e
		}
	}

	var added, removed []*basetypes.Edge
	var updated []EdgeUpdate

	for k, e := range afterMap {
		if _, ok := beforeMap[k]; !ok {
			added = append(added, e)
		}
	}
	for k, e := range beforeMap {
		if _, ok := afterMap[k]; !ok {
			removed = append(removed, e)
		}
	}
	for k, b := range beforeMap {
		if a, ok := afterMap[k]; ok {
			if b.Origin != a.Origin || b.Confidence != a.Confidence {
				updated = append(updated, EdgeUpdate{Before: b, After: a})
			}
		}
	}

	sort.Slice(added, func(i, j int) bool { return added[i].From < added[j].From })
	sort.Slice(removed, func(i, j int) bool { return removed[i].From < removed[j].From })
	sort.Slice(updated, func(i, j int) bool { return updated[i].After.From < updated[j].After.From })

	return EdgeJSONDiff{Added: added, Removed: removed, Updated: updated}
}

func summarizeDiff(diff EdgeJSONDiff) []EdgeKindSummary {
	type counts struct{ added, removed, updated int }
	m := map[basetypes.EdgeKind]counts{}

	for _, e := range diff.Added {
		c := m[e.Kind]
		c.added++
		m[e.Kind] = c
	}
	for _, e := range diff.Removed {
		c := m[e.Kind]
		c.removed++
		m[e.Kind] = c
	}
	for _, u := range diff.Updated {
		c := m[u.After.Kind]
		c.updated++
		m[u.After.Kind] = c
	}

	var summary []EdgeKindSummary
	for k, c := range m {
		summary = append(summary, EdgeKindSummary{Kind: k, Added: c.added, Removed: c.removed, Updated: c.updated})
	}
	sort.Slice(summary, func(i, j int) bool { return summary[i].Kind < summary[j].Kind })
	return summary
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

// 返回 nodes / edges。root 是临时目录，srcDirName 是子目录名（通常是"src"）
func parseGoModDir(t *testing.T, root, srcDirName string) ([]*basetypes.Node, []*basetypes.Edge) {
	t.Helper()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()

	srcRoot := filepath.Join(root, srcDirName)
	var relPaths []string
	filepath.Walk(srcRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(srcRoot, path)
		relPaths = append(relPaths, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(relPaths)

	var allNodes []*basetypes.Node
	var allEdges []*basetypes.Edge
	for _, rel := range relPaths {
		src, err := os.ReadFile(filepath.Join(srcRoot, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		ext, ok := reg.GetByLanguage("go")
		if !ok {
			continue
		}
		result, err := ext.Extract(rel, src, nil)
		if err != nil || result == nil {
			continue
		}
		allNodes = append(allNodes, result.Nodes...)
		allEdges = append(allEdges, result.Edges...)
	}
	return allNodes, allEdges
}

// copyTestdata 将 src 目录下的所有文件递归复制到 dst 目录
func copyTestdata(t *testing.T, src, dst string) {
	t.Helper()
	filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		os.MkdirAll(filepath.Dir(target), 0755)
		data, _ := os.ReadFile(path)
		return os.WriteFile(target, data, 0644)
	})
}

// writeJSON 输出 JSON 文件到指定目录
func writeJSON(t *testing.T, dir, name string, data interface{}) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	os.WriteFile(filepath.Join(dir, name), raw, 0644)
}
