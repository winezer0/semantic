package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"
	graph_memory "github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/csharp"
	"go.uber.org/zap"
)

const csSvc = `namespace A {
    public class Svc {
        public void Run() {}
        public void Stop() {}
    }
}
`

// `using` 指令绑定命名空间而非名称，因此跨文件情况依赖于仓库唯一名称解析。
func TestCSharp_DeclaredParamTypeResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Svc.cs": csSvc,
		"B/App.cs": `namespace B {
    public class App {
        public void Handle(Svc s) {
            s.Run();
        }
    }
}
`,
	})
	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	res, err := p.Enrich(context.Background(), g, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("enrich result: edges_added=%d edges_confirmed=%d", res.EdgesAdded, res.EdgesConfirmed)
	caller := nodeByNameKind(t, g, "Handle", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "Run", basetypes.KindMethod)
	t.Logf("caller=%s target=%s", caller.ID, target.ID)
	svcNodes := graph_memory.MustReadNodesByName(context.Background(), g, "Svc")
	t.Logf("Svc nodes: %d", len(svcNodes))
	for _, n := range svcNodes {
		t.Logf("  Svc: ID=%s Kind=%s", n.ID, n.Kind)
		for _, e := range memstore.MustReadInEdges(context.Background(), g, n.ID) {
			t.Logf("    in-edge: From=%s Kind=%s", e.From, e.Kind)
		}
	}
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("annotated-param call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "csharp-types")
	if res.EdgesConfirmed+res.EdgesAdded == 0 {
		t.Errorf("result reported no edge work: %+v", res)
	}
}

// `Svc s = new Svc()` 和 `var s = new Svc()` 都确定了接收者类型。
func TestCSharp_ConstructorInferenceResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Svc.cs": csSvc,
		"B/App.cs": `namespace B {
    public class App {
        public void Declared() {
            Svc s = new Svc();
            s.Run();
        }

        public void Inferred() {
            var s = new Svc();
            s.Stop();
        }
    }
}
`,
	})
	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	declared := nodeByNameKind(t, g, "Declared", basetypes.KindMethod)
	run := nodeByNameKind(t, g, "Run", basetypes.KindMethod)
	if callEdgeTo(g, declared.ID, run.ID) == nil {
		t.Fatalf("declared-type call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, declared.ID))
	}
	inferred := nodeByNameKind(t, g, "Inferred", basetypes.KindMethod)
	stop := nodeByNameKind(t, g, "Stop", basetypes.KindMethod)
	if callEdgeTo(g, inferred.ID, stop.ID) == nil {
		t.Fatalf("var-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, inferred.ID))
	}
}

// 基类列表在语法上不分割基类和接口——已解析节点的类型必须能区分。
func TestCSharp_BaseListImplementsAndExtends(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Svc.cs": csSvc,
		"A/IGreeter.cs": `namespace A {
    public interface IGreeter {
        void Greet();
    }
}
`,
		"B/Impl.cs": `namespace B {
    public class Impl : Svc, IGreeter {
        public void Greet() {}
    }
}
`,
	})
	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	impl := nodeByNameKind(t, g, "Impl", basetypes.KindType)
	svc := nodeByNameKind(t, g, "Svc", basetypes.KindType)
	iface := nodeByNameKind(t, g, "IGreeter", basetypes.KindInterface)

	ee := edgeBetween(g, impl.ID, basetypes.EdgeExtends, svc.ID)
	if ee == nil {
		t.Fatalf("extends edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	}
	assertASTProvenance(t, ee, "csharp-types")

	ie := edgeBetween(g, impl.ID, basetypes.EdgeImplements, iface.ID)
	if ie == nil {
		t.Fatalf("implements edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	}
	assertASTProvenance(t, ie, "csharp-types")
}

// this 限定的调用、类型化字段和类型化自动属性都在类内解析。
func TestCSharp_ThisFieldAndPropertyReceivers(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Svc.cs": csSvc,
		"B/App.cs": `namespace B {
    public class App {
        private Svc worker;
        public Svc Backup { get; set; }

        public void Direct() {
            this.Helper();
        }

        public void Helper() {
            this.worker.Run();
            this.Backup.Stop();
        }
    }
}
`,
	})
	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	direct := nodeByNameKind(t, g, "Direct", basetypes.KindMethod)
	helper := nodeByNameKind(t, g, "Helper", basetypes.KindMethod)
	if callEdgeTo(g, direct.ID, helper.ID) == nil {
		t.Fatalf("this.Helper() not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, direct.ID))
	}
	run := nodeByNameKind(t, g, "Run", basetypes.KindMethod)
	if callEdgeTo(g, helper.ID, run.ID) == nil {
		t.Fatalf("this.worker.Run() not resolved through field type; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
	stop := nodeByNameKind(t, g, "Stop", basetypes.KindMethod)
	if callEdgeTo(g, helper.ID, stop.ID) == nil {
		t.Fatalf("this.Backup.Stop() not resolved through property type; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

func TestCSharp_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"A/Svc.cs": csSvc,
		"A/Alt.cs": `namespace A {
    public class Alt {
        public void Run() {}
    }
}
`,
		"B/App.cs": `namespace B {
    public class App {
        public void Main() {
            object s;
            s = new Svc();
            s = new Alt();
            s.Run();
        }
    }
}
`,
	})
	p := NewProvider(csharp.CSharpSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "Main", basetypes.KindMethod)
	assertUntouched(t, g, caller.ID, "Run", "csharp-types")
}
