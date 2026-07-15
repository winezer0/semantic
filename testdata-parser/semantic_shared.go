package testsemmgr

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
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
func parseDir(t *testing.T, root, langDir string) ([]*basetypes.Node, []*basetypes.Edge) {
	t.Helper()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()

	langRoot := filepath.Join(root, "testdata", langDir)
	var relPaths []string
	filepath.Walk(langRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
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
		ext, ok := reg.GetByLanguage(langDirToExt(langDir))
		if !ok {
			continue
		}
		result, err := ext.Extract(rel, src)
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
		result, err := ext.Extract(rel, src)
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