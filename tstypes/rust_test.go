package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"
	graph_memory "github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/rust"
	"go.uber.org/zap"
)

const rustSvc = `pub struct Svc {
    count: u32,
}

impl Svc {
    pub fn run(&self) {}
    pub fn stop(&self) {}
}
`

func TestRust_DeclaredParamTypeResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/app.rs": `use crate::engine::Svc;

pub fn handle(s: &Svc) {
    s.run();
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	res, err := p.Enrich(context.Background(), g, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("enrich result: edges_added=%d edges_confirmed=%d", res.EdgesAdded, res.EdgesConfirmed)
	caller := nodeByNameKind(t, g, "handle", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	t.Logf("caller=%s target=%s", caller.ID, target.ID)
	t.Logf("Svc nodes: %d", len(graph_memory.MustReadNodesByName(context.Background(), g, "Svc")))
	for _, n := range graph_memory.MustReadNodesByName(context.Background(), g, "Svc") {
		t.Logf("  Svc: ID=%s Kind=%s", n.ID, n.Kind)
		t.Logf("  InEdges count: %d", len(memstore.MustReadInEdges(context.Background(), g, n.ID)))
		for _, e := range memstore.MustReadInEdges(context.Background(), g, n.ID) {
			t.Logf("    edge: From=%s Kind=%s", e.From, e.Kind)
		}
	}
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("annotated-param call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "rust-types")
	if res.EdgesConfirmed+res.EdgesAdded == 0 {
		t.Errorf("result reported no edge work: %+v", res)
	}
}

// 两种构造函数形态都确定接收者：结构体表达式和 `T::new()` 约定。
func TestRust_ConstructorInferenceResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/app.rs": `use crate::engine::Svc;

pub fn literal() {
    let s = Svc { count: 0 };
    s.run();
}

pub fn convention() {
    let s = Svc::new();
    s.stop();
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	literal := nodeByNameKind(t, g, "literal", basetypes.KindFunction)
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, literal.ID, run.ID) == nil {
		t.Fatalf("struct-expression call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, literal.ID))
	}
	convention := nodeByNameKind(t, g, "convention", basetypes.KindFunction)
	stop := nodeByNameKind(t, g, "stop", basetypes.KindMethod)
	if callEdgeTo(g, convention.ID, stop.ID) == nil {
		t.Fatalf("Svc::new() call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, convention.ID))
	}
}

// 两个同名结构体：use 路径提示选择匹配的模块文件。
func TestRust_ImportHintDisambiguates(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/legacy.rs": rustSvc,
		"src/app.rs": `use crate::engine::Svc;

pub fn main() {
    let s = Svc::new();
    s.run();
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	if len(callEdgesNamed(g, caller.ID, "run")) == 0 {
		t.Fatalf("use-hinted call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestRust_ImplTraitImplementsSynthesis(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/greeter.rs": `pub trait Greeter {
    fn greet(&self);
}
`,
		"src/widget.rs": `use crate::greeter::Greeter;

pub struct Widget {
    id: u32,
}

impl Greeter for Widget {
    fn greet(&self) {}
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	widget := nodeByNameKind(t, g, "Widget", basetypes.KindType)
	trait := nodeByNameKind(t, g, "Greeter", basetypes.KindInterface)
	e := edgeBetween(g, widget.ID, basetypes.EdgeImplements, trait.ID)
	if e == nil {
		t.Fatalf("implements edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, widget.ID))
	}
	assertASTProvenance(t, e, "rust-types")
}

// self 限定的调用和结构体字段接收者通过 impl 块解析，字段在结构体上声明。
func TestRust_SelfAndFieldReceivers(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/app.rs": `use crate::engine::Svc;

pub struct App {
    worker: Svc,
}

impl App {
    pub fn direct(&self) {
        self.helper();
    }

    pub fn helper(&self) {
        self.worker.run();
    }
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	direct := nodeByNameKind(t, g, "direct", basetypes.KindMethod)
	helper := nodeByNameKind(t, g, "helper", basetypes.KindMethod)
	if callEdgeTo(g, direct.ID, helper.ID) == nil {
		t.Fatalf("self.helper() not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, direct.ID))
	}
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, helper.ID, run.ID) == nil {
		t.Fatalf("self.worker.run() not resolved through field type; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

// 从裸调用初始化的局部变量采用被调用者声明的返回类型。
func TestRust_FunctionReturnTypePropagates(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/app.rs": `use crate::engine::Svc;

pub fn build() -> Svc {
    Svc { count: 0 }
}

pub fn main() {
    let s = build();
    s.run();
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, run.ID) == nil {
		t.Fatalf("return-type-propagated call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestRust_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/engine.rs": rustSvc,
		"src/alt.rs": `pub struct Alt {
    id: u32,
}

impl Alt {
    pub fn run(&self) {}
}
`,
		"src/app.rs": `use crate::alt::Alt;
use crate::engine::Svc;

pub fn main() {
    let mut s = Svc::new();
    s = Alt::new();
    s.run();
}
`,
	})
	p := NewProvider(rust.RustSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	assertUntouched(t, g, caller.ID, "run", "rust-types")
}
