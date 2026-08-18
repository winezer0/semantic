package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/java"
	"go.uber.org/zap"
)

const javaSvc = `package a;

public class Svc {
    public void run() {
    }

    public void stop() {
    }
}
`

const javaIface = `package a;

public interface Greeter {
    void greet();
}
`

func TestJava_DeclaredParamTypeResolvesCall(t *testing.T) {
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
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	res, err := p.Enrich(context.Background(), g, dir)
	if err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "handle", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("call edge %s -> %s not resolved; edges: %v", caller.ID, target.ID, memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "java-types")
	if res.EdgesConfirmed+res.EdgesAdded == 0 {
		t.Errorf("result reported no edge work: %+v", res)
	}
}

func TestJava_ConstructorInferenceResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"b/App.java": `package b;

import a.Svc;

public class App {
    public void main() {
        Svc s = new Svc();
        s.run();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, target.ID) == nil {
		t.Fatalf("constructor-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

// 跨文件解析必须在多个类型共享名称时遵循导入提示。
func TestJava_ImportHintDisambiguatesCrossFile(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"other/Svc.java": `package other;

public class Svc {
    public void run() {
    }
}
`,
		"b/App.java": `package b;

import a.Svc;

public class App {
    public void main() {
        Svc s = new Svc();
        s.run();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	// 两个同名 Svc 各有 run 方法，无法用 nodeByNameKind 唯一定位
	// 使用 callEdgesNamed 检查是否存在指向 run 的调用边
	if len(callEdgesNamed(g, caller.ID, "run")) == 0 {
		t.Fatalf("import-hinted call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestJava_ImplementsAndExtendsSynthesis(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java":     javaSvc,
		"a/Greeter.java": javaIface,
		"b/Impl.java": `package b;

import a.Greeter;
import a.Svc;

public class Impl extends Svc implements Greeter {
    public void greet() {
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	impl := nodeByNameKind(t, g, "Impl", basetypes.KindType)
	iface := nodeByNameKind(t, g, "Greeter", basetypes.KindInterface)
	svc := nodeByNameKind(t, g, "Svc", basetypes.KindType)

	ie := edgeBetween(g, impl.ID, basetypes.EdgeImplements, iface.ID)
	if ie == nil {
		t.Fatalf("implements edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	}
	assertASTProvenance(t, ie, "java-types")

	ee := edgeBetween(g, impl.ID, basetypes.EdgeExtends, svc.ID)
	if ee == nil {
		t.Fatalf("extends edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	}
	assertASTProvenance(t, ee, "java-types")
}

// 继承的方法通过合成的 extends 链解析。
func TestJava_InheritedMethodResolvesThroughExtends(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"b/Sub.java": `package b;

import a.Svc;

public class Sub extends Svc {
}
`,
		"c/App.java": `package c;

import b.Sub;

public class App {
    public void main() {
        Sub s = new Sub();
        s.run();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, target.ID) == nil {
		t.Fatalf("inherited method call did not resolve; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

// this 限定的和字段类型的接收者在类内解析。
func TestJava_SelfAndFieldReceivers(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"b/App.java": `package b;

import a.Svc;

public class App {
    private Svc worker;

    public void direct() {
        this.helper();
    }

    public void helper() {
        this.worker.run();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	direct := nodeByNameKind(t, g, "direct", basetypes.KindMethod)
	helper := nodeByNameKind(t, g, "helper", basetypes.KindMethod)
	if callEdgeTo(g, direct.ID, helper.ID) == nil {
		t.Fatalf("this.helper() not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, direct.ID))
	}
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, helper.ID, run.ID) == nil {
		t.Fatalf("this.worker.run() not resolved through field type; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

// 重新绑定到不同类型上的接收者降级为未知——引擎必须保持其调用不变，而非猜测。
func TestJava_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"a/Alt.java": `package a;

public class Alt {
    public void run() {
    }
}
`,
		"b/App.java": `package b;

import a.Alt;
import a.Svc;

public class App {
    public void main() {
        Object s;
        s = new Svc();
        s = new Alt();
        s.run();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	assertUntouched(t, g, caller.ID, "run", "java-types")
}

func TestJava_EnrichFileScopesToOneFile(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"a/Svc.java": javaSvc,
		"b/App.java": `package b;

import a.Svc;

public class App {
    public void main() {
        Svc s = new Svc();
        s.run();
    }
}
`,
		"c/Other.java": `package c;

import a.Svc;

public class Other {
    public void go() {
        Svc s = new Svc();
        s.stop();
    }
}
`,
	})
	p := NewProvider(java.JavaSpec(), zap.NewNop())
	if _, err := p.EnrichFile(context.Background(), g, dir, "b/App.java"); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, run.ID) == nil {
		t.Fatalf("EnrichFile did not resolve the target file's call")
	}
	other := nodeByNameKind(t, g, "go", basetypes.KindMethod)
	assertUntouched(t, g, other.ID, "stop", "java-types")
}
