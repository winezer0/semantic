package tstypes

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/tstypes/lang/java"
	"go.uber.org/zap"
)

// indexRepoInto extracts every file under one repo root and adds the
// nodes/edges to g under the given repo prefix — the same prefixing the
// MultiIndexer applies (node ID / FilePath / edge endpoints gain a
// `prefix/` and PkgName is stamped). Returns the on-disk root.
func indexRepoInto(t *testing.T, g *graph_memory.MemoryStore, prefix string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()
	for rel, content := range files {
		abs := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		lang, ok := reg.DetectLanguage(rel)
		if !ok {
			t.Fatalf("no language for %s", rel)
		}
		ext, ok := reg.GetByLanguage(lang)
		if !ok {
			t.Fatalf("no extractor for %s", lang)
		}
		res, err := ext.Extract(rel, []byte(content), nil)
		if err != nil {
			t.Fatalf("extract %s: %v", rel, err)
		}
		if res.Tree != nil {
			res.Tree.Close()
		}
		prefixNodesEdges(prefix, res.Nodes, res.Edges)
		g.AddBatch(res.Nodes, res.Edges)
	}
	return dir
}

// prefixNodesEdges mirrors the indexer's repo-prefixing for test graphs.
func prefixNodesEdges(prefix string, nodes []*basetypes.Node, edges []*basetypes.Edge) {
	if prefix == "" {
		return
	}
	p := prefix + "/"
	for _, n := range nodes {
		n.ID = p + n.ID
		n.FilePath = p + n.FilePath
		n.RepoPrefix = prefix
	}
	for _, e := range edges {
		e.From = p + e.From
		if !strings.HasPrefix(e.To, "UNRS::") {
			e.To = p + e.To
		}
		e.SourceFile = p + e.SourceFile
	}
}

// 在多仓库模式下，两个仓库可以共享一个相对路径。languageFiles 必须将文件选择限定在
// 实际被富化的仓库上——绝不因为相对路径恰好在两个根目录下都存在就为仓库 B 的节点读取仓库 A 的字节。
func TestEnrich_MultiRepoPathCollisionDoesNotContaminate(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()

	// Both repos define pkg/Svc.java + pkg/App.java at the SAME relative
	// paths, but with different method names. Repo A's App calls a.run();
	// repo B's App calls b.go(). If file selection leaked across repos,
	// enriching one root would parse the other repo's bytes for the
	// colliding path.
	repoA := map[string]string{
		"pkg/Svc.java": `package pkg;
public class Svc {
    public void run() {}
}
`,
		"pkg/App.java": `package pkg;
public class App {
    public void main() {
        Svc s = new Svc();
        s.run();
    }
}
`,
	}
	repoB := map[string]string{
		"pkg/Svc.java": `package pkg;
public class Svc {
    public void go() {}
}
`,
		"pkg/App.java": `package pkg;
public class App {
    public void main() {
        Svc s = new Svc();
        s.go();
    }
}
`,
	}
	rootA := indexRepoInto(t, g, "repoA", repoA)
	rootB := indexRepoInto(t, g, "repoB", repoB)

	p := NewProvider(java.JavaSpec(), zap.NewNop())
	resA, err := p.EnrichRepo(context.Background(), g, "repoA", rootA)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("repoA enrich: edges_added=%d edges_confirmed=%d", resA.EdgesAdded, resA.EdgesConfirmed)
	// Debug: check Svc node and its members
	for _, n := range graph_memory.MustReadNodesByName(context.Background(), g, "Svc") {
		t.Logf("Svc node: ID=%s Kind=%s File=%s RepoPrefix=%s", n.ID, n.Kind, n.FilePath, n.RepoPrefix)
		for _, e := range graph_memory.MustReadInEdges(context.Background(), g, n.ID) {
			t.Logf("  in-edge: From=%s Kind=%s", e.From, e.Kind)
		}
	}
	resB, err := p.EnrichRepo(context.Background(), g, "repoB", rootB)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("repoB enrich: edges_added=%d edges_confirmed=%d", resB.EdgesAdded, resB.EdgesConfirmed)

	// Repo A's main must call repoA Svc.run, and nothing in repo A may
	// point at a repoB target.
	mainA := graph_memory.MustReadNodesByName(context.Background(), g, "main")
	var mainANode *basetypes.Node
	for _, n := range mainA {
		if n.Kind == basetypes.KindMethod && strings.HasPrefix(n.ID, "repoA/") {
			mainANode = n
			break
		}
	}
	if mainANode == nil {
		t.Fatal("repo A main method not found")
	}
	runA := graph_memory.MustReadNodesByName(context.Background(), g, "run")
	var runANode *basetypes.Node
	for _, n := range runA {
		if n.Kind == basetypes.KindMethod && strings.HasPrefix(n.ID, "repoA/") {
			runANode = n
			break
		}
	}
	if runANode == nil {
		t.Fatal("repo A run method not found")
	}
	if callEdgeTo(g, mainANode.ID, runANode.ID) == nil {
		t.Fatalf("repo A call run() not resolved within repo A; edges: %v", graph_memory.MustReadOutEdges(context.Background(), g, mainANode.ID))
	}
	for _, e := range graph_memory.MustReadOutEdges(context.Background(), g, mainANode.ID) {
		if strings.HasPrefix(e.To, "repoB/") {
			t.Fatalf("repo A edge leaked into repo B target: %s -> %s", e.From, e.To)
		}
	}

	// Repo B's main must call repoB Svc.go, and nothing in repo B may
	// point at a repoA target.
	mainB := graph_memory.MustReadNodesByName(context.Background(), g, "main")
	var mainBNode *basetypes.Node
	for _, n := range mainB {
		if n.Kind == basetypes.KindMethod && strings.HasPrefix(n.ID, "repoB/") {
			mainBNode = n
			break
		}
	}
	if mainBNode == nil {
		t.Fatal("repo B main method not found")
	}
	goB := graph_memory.MustReadNodesByName(context.Background(), g, "go")
	var goBNode *basetypes.Node
	for _, n := range goB {
		if n.Kind == basetypes.KindMethod && strings.HasPrefix(n.ID, "repoB/") {
			goBNode = n
			break
		}
	}
	if goBNode == nil {
		t.Fatal("repo B go method not found")
	}
	if callEdgeTo(g, mainBNode.ID, goBNode.ID) == nil {
		t.Fatalf("repo B call go() not resolved within repo B; edges: %v", graph_memory.MustReadOutEdges(context.Background(), g, mainBNode.ID))
	}
	for _, e := range graph_memory.MustReadOutEdges(context.Background(), g, mainBNode.ID) {
		if strings.HasPrefix(e.To, "repoA/") {
			t.Fatalf("repo B edge leaked into repo A target: %s -> %s", e.From, e.To)
		}
	}

	_ = rootB
}
