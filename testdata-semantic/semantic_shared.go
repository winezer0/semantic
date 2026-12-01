package testsemmgr

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/semmgr"
	"github.com/winezer0/semantic/semtypes"
)

// ===================== Paths =====================
var vulnDemoRoot = func() string {
	_, currentFile, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", "..", "vulndemo"))
}()

func easyFixtureRoot(lang string) string {
	return filepath.Join(vulnDemoRoot, "easy", lang)
}
func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Dir(wd)
}

// parseDir parses all files in a directory into nodes/edges.
// Only processes files matching the extractor's Extensions(), skipping binaries/build artifacts.
func parseDir(t *testing.T, root, langDir string) ([]*basetypes.Node, []*basetypes.Edge) {
	t.Helper()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()
	ext, ok := reg.GetByLanguage(langDirToExt(langDir))
	if !ok {
		return nil, nil
	}
	// Build extension set for fast filtering.
	extSet := make(map[string]bool, len(ext.Extensions()))
	for _, e := range ext.Extensions() {
		extSet[e] = true
	}
	langRoot := filepath.Join(root, "testdata", langDir)
	if absoluteRoot, err := filepath.Abs(root); err == nil {
		if semanticRoot, rootErr := filepath.Abs(repoRootDir(t)); rootErr == nil && absoluteRoot == semanticRoot {
			langRoot = easyFixtureRoot(langDir)
		}
	}
	if _, err := os.Stat(langRoot); err != nil {
		t.Fatalf("fixture root %s: %v", langRoot, err)
	}
	var relPaths []string
	filepath.Walk(langRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		// Skip files not matching registered extensions.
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

// newStore creates a MemoryStore.
func newStore(nodes []*basetypes.Node, edges []*basetypes.Edge) memstore.ContextStore {
	return memstore.NewMemoryStore(nodes, edges)
}

// ===================== LSP Availability Check =====================
// assertLSPProviderReady checks whether the LSP Provider for the given language is actually available.
// The check flow is done inside lspcheck:
//  1. Project config file validation: when spec.ProjectConfigFiles is non-empty, check for required files under absRoot
//  2. LSP startup handshake: initialize/initialized full flow
func assertLSPProviderReady(t *testing.T, mgr *semmgr.Manager, lang string, absRoot string) {
	t.Helper()
	p := mgr.ProviderForLanguage(lang)
	if p == nil {
		if os.Getenv("TEST_LSP_STRICT") == "1" {
			t.Fatalf("no available LSP provider for language %s", lang)
		}
		t.Skipf("no available LSP provider for language %s", lang)
	}
	if err := p.HealthCheck(absRoot); err != nil {
		if os.Getenv("TEST_LSP_STRICT") == "1" {
			t.Fatalf("LSP provider %s health check failed: %v", p.Name(), err)
		}
		t.Skipf("LSP provider %s health check failed: %v", p.Name(), err)
	}
	t.Logf("LSP provider ready: %s", p.Name())
}

// skipUnlessLSPEnabled skips LSP integration tests by default; only runs when TEST_LSP=1.
// LSP tests depend on external binary startup and are slow (typically 30s-15min), unsuitable for regular CI.
func skipUnlessLSPEnabled(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_LSP") == "" && os.Getenv("TEST_LSP_STRICT") != "1" {
		t.Skip("LSP tests disabled; set TEST_LSP=1 to run")
	}
}

// ===================== ID-format-agnostic Matching =====================
type edgeMatch struct {
	FromKind basetypes.NodeKind
	FromName string
	FromFile string
	ToKind   basetypes.NodeKind
	ToName   string
	ToFile   string
	Kind     basetypes.EdgeKind
}

func findEdge(store memstore.ContextStore, m edgeMatch) (*basetypes.Edge, error) {
	edges, err := store.AllEdgesContext(context.Background())
	if err != nil {
		return nil, err
	}
	for _, e := range edges {
		if e == nil || e.Kind != m.Kind {
			continue
		}
		fn := basetypes.ToNodeFromID(e.From)
		tn := basetypes.ToNodeFromID(e.To)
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
		return e, nil
	}
	return nil, nil
}
func assertEdge(t *testing.T, store memstore.ContextStore, m edgeMatch) {
	t.Helper()
	e, err := findEdge(store, m)
	if err != nil {
		t.Fatalf("read graph edges: %v", err)
	}
	if e == nil {
		t.Errorf("edge not found: %s(%s) --%s--> %s(%s)",
			m.FromName, m.FromFile, m.Kind, m.ToName, m.ToFile)
	}
}
func requireLSPEdge(t *testing.T, store memstore.ContextStore, m edgeMatch) *basetypes.Edge {
	t.Helper()
	e, err := findEdge(store, m)
	if err != nil {
		t.Fatalf("read graph edges: %v", err)
	}
	if e == nil {
		t.Fatalf("LSP did not produce expected edge: %s(%s) --%s--> %s(%s)",
			m.FromName, m.FromFile, m.Kind, m.ToName, m.ToFile)
	}
	return e
}

// requireLSPConfirmedEdge requires semantic evidence, rather than an unchanged AST edge.
func requireLSPConfirmedEdge(t *testing.T, store memstore.ContextStore, m edgeMatch, provider string) {
	t.Helper()
	edge := requireLSPEdge(t, store, m)
	if (edge.Origin != basetypes.OriginLSPResolved && edge.Origin != basetypes.OriginLSPDispatch) || basetypes.IsUnresolvedTarget(edge.To) {
		t.Fatalf("expected resolved LSP edge, got %+v", edge)
	}
	if edge.Meta[basetypes.MetaSemanticSource] != provider {
		t.Fatalf("expected provider %q, got %+v", provider, edge.Meta)
	}
}

// requireLSPResults fails semantic regressions after provider readiness was checked.
func requireLSPResults(t *testing.T, results []*semtypes.EnrichResult, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("EnrichAll: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("LSP returned no results")
	}
}

// assertExternalSymbolEdge verifies that an edge to an external symbol exists and its target
// node prefix matches expectedPrefix. expectedPrefix is "NODE" or "UNRS", used to verify
// whether external symbols are correctly resolved.
// Matching rules:
//   - typeName != "" → method call (KindMethod), match by TypeName+Method
//   - typeName == "" → function call (KindFunction), match by Name (method param used as function name)
func assertExternalSymbolEdge(t *testing.T, store memstore.ContextStore,
	fromName, fromFile, kind string,
	pkgName, typeName, method, expectedPrefix string) {
	t.Helper()
	edges, err := store.AllEdgesContext(context.Background())
	if err != nil {
		t.Fatalf("read graph edges: %v", err)
	}
	for _, e := range edges {
		if e == nil || string(e.Kind) != kind {
			continue
		}
		fn := basetypes.ToNodeFromID(e.From)
		if fn.Name != fromName || fn.FilePath != fromFile {
			continue
		}
		tn := basetypes.ToNodeFromID(e.To)
		if tn.PkgName != pkgName {
			continue
		}
		// typeName non-empty → method call; typeName empty → function call
		if typeName != "" {
			// Existing parser-created external method nodes may encode the
			// method in Name while canonical go/types nodes use Method.
			if tn.TypeName != typeName || (tn.Method != method && !(tn.Method == "" && tn.Name == method)) {
				continue
			}
		} else {
			// Function call names go in the Name field, not the Method field.
			if tn.Name != method {
				continue
			}
		}
		// Verify prefix.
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

// ===================== Edge Diff =====================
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
			if b.Origin != a.Origin {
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

// Returns nodes / edges. root is the temp directory, srcDirName is the subdirectory name (usually "src").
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

// copyTestdata recursively copies all files from src to dst.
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

// writeJSON writes a JSON file to the specified directory.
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
