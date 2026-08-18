package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/csharp"
	"github.com/winezer0/semantic/tstypes/lang/java"
	"go.uber.org/zap"
)

// 当声明的超类型边必须改变 KIND 时（C# 基类列表向解析为接口的桩发出 `extends`），
// 引擎不得原地变异现有边的 Kind：ReindexEdge 从已翻转的 Kind 重建旧逻辑键，
// 导致桩的 inEdges 桶永远不会被清理并泄漏过期引用。修复方法删除旧边并添加新类型的边。
func TestCSharp_SupertypeKindFlipLeavesNoStaleAdjacency(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Greeter.cs": `namespace A {
    public interface Greeter { void Greet(); }
}
`,
		"B/Impl.cs": `namespace B {
    public class Impl : Greeter { public void Greet() {} }
}
`,
	})
	impl := nodeByNameKind(t, g, "Impl", basetypes.KindType)
	greeter := nodeByNameKind(t, g, "Greeter", basetypes.KindInterface)

	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}

	// Exactly one supertype edge from Impl, and it is implements→Greeter.
	var supers []*basetypes.Edge
	for _, e := range memstore.MustReadOutEdges(context.Background(), g, impl.ID) {
		if e.Kind == basetypes.EdgeExtends || e.Kind == basetypes.EdgeImplements {
			supers = append(supers, e)
		}
	}
	if len(supers) != 1 {
		t.Fatalf("want exactly 1 supertype edge, got %d: %v", len(supers), supers)
	}
	if supers[0].Kind != basetypes.EdgeImplements || supers[0].To != greeter.ID {
		t.Fatalf("supertype edge = %s -> %s, want implements -> %s", supers[0].Kind, supers[0].To, greeter.ID)
	}

	// The original stub target's inEdges bucket must hold no leftover
	// reference to the (now-retargeted) edge. The in-place kind flip left
	// one behind because removeEdgeFromBucket was handed the post-flip key.
	if stale := memstore.MustReadInEdges(context.Background(), g, "UNRS::Greeter"); len(stale) != 0 {
		t.Fatalf("stub UNRS::Greeter retains %d stale in-edge(s): %v", len(stale), stale)
	}

	// The resolved interface must carry exactly the one implements in-edge.
	implCount := 0
	for _, e := range memstore.MustReadInEdges(context.Background(), g, greeter.ID) {
		if e.Kind == basetypes.EdgeImplements {
			implCount++
		}
	}
	if implCount != 1 {
		t.Fatalf("Greeter has %d implements in-edges, want 1", implCount)
	}

}

// 一个驳斥所有仓库内候选项的导入提示意味着真正目标是图中不包含的外部/标准库依赖。
// 引擎不得回退到唯一的同名仓库类型——那会产生掩盖依赖的错误边。
func TestJava_ImportHintRefutingAllCandidatesResolvesNothing(t *testing.T) {
	t.Parallel()
	// The repo has exactly one type named Logger, in pkg `a`. App imports a
	// DIFFERENT Logger (an external `org.slf4j.Logger`), so the hint points
	// at org/slf4j, which the repo-local a/Logger.java does not satisfy.
	g, dir := buildFixture(t, map[string]string{
		"a/Logger.java": `package a;

public class Logger {
    public void info() {}
}
`,
		"b/App.java": `package b;

import org.slf4j.Logger;

public class App {
    public void run() {
        Logger log = makeLogger();
        log.info();
    }

    private Logger makeLogger() { return null; }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	// info() must NOT resolve to the repo-local a/Logger.java::Logger.info:
	// the import hint refuted that candidate.
	localInfo := "a/Logger.java::Logger.info"
	if e := callEdgeTo(g, run.ID, localInfo); e != nil {
		t.Fatalf("info() falsely resolved to repo-local %s despite import hint pointing at org.slf4j", localInfo)
	}
}

// confirmAST 绝不能降级有效来源已经比 AST 等级更强的边，即使该强度仅存在于
// Meta[basetypes.MetaSemanticSource] 中而 Origin 未设置（遗留的编译器确认边）。
// 旧的守卫要求 Origin != ""，因此会覆盖这些边的等级和 semantic_source。
func TestConfirmAST_DoesNotDowngradeLegacyCompilerConfirmedEdge(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"b/App.java": `package b;

import a.Svc;

public class App {
    public void handle(Svc s) {
        s.run();
    }
}
`,
	})
	caller := nodeByNameKind(t, g, "handle", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)

	// Simulate a legacy compiler-grade edge: a resolved calls edge whose
	// strength is recorded only in semantic_source, with Origin unset
	// (edges minted before Origin stamping). Its effective origin is
	// lsp_resolved (rank 6).
	g.AddEdge(&basetypes.Edge{
		From:            caller.ID,
		To:              target.ID,
		Kind:            basetypes.EdgeCalls,
		SourceFile:      "b/App.java",
		Line:            7,
		Confidence:      1.0,
		ConfidenceLabel: basetypes.ConfLabelExtracted,
		Origin:          "", // legacy: tier lives in Meta only
		Meta:            map[string]any{basetypes.MetaSemanticSource: "java-lsp"},
	})

	a := newApplier(context.Background(), g, java.JavaSpec(), "java-types")
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatal("seed edge missing")
	}
	if a.confirmAST(e) {
		t.Fatalf("confirmAST reported a change on a stronger-than-AST edge")
	}
	if got := effectiveOrigin(e); basetypes.OriginRank(got) < basetypes.OriginRank(basetypes.OriginLSPResolved) {
		t.Fatalf("effective origin downgraded to %q (rank %d), want >= lsp_resolved", got, basetypes.OriginRank(got))
	}
	if e.Meta[basetypes.MetaSemanticSource] != "java-lsp" {
		t.Fatalf("semantic_source clobbered to %v, want java-lsp", e.Meta[basetypes.MetaSemanticSource])
	}

	_ = dir
}
