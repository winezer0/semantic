package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/python"
	"go.uber.org/zap"
)

const pySvc = `class Svc:
    def run(self):
        pass

    def stop(self):
        pass
`

func TestPython_AnnotatedParamResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py": pySvc,
		"app/main.py": `from app.svc import Svc


def handle(s: Svc):
    s.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "handle", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("annotated-param call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "python-types")
}

// `s = Svc()` 是基于约定的构造函数推断——它必须仅在 Svc 解析为真实类节点时触发。
func TestPython_ConstructorInferenceResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py": pySvc,
		"app/main.py": `from app.svc import Svc


def main():
    s = Svc()
    s.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, target.ID) == nil {
		t.Fatalf("constructor-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

// 首字母大写的工厂函数（不是类）不得确定接收者类型。
func TestPython_CapitalizedFactoryDoesNotGround(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/util.py": `def Build():
    return object()
`,
		"app/main.py": `from app.util import Build


def main():
    s = Build()
    s.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	assertUntouched(t, g, caller.ID, "run", "python-types")
}

func TestPython_ImportHintDisambiguates(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py":   pySvc,
		"other/svc.py": pySvc,
		"app/main.py": `from app.svc import Svc


def main():
    s = Svc()
    s.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	// 两个同名 Svc 各有 run 方法，使用 callEdgesNamed 检查是否存在指向 run 的调用边
	if len(callEdgesNamed(g, caller.ID, "run")) == 0 {
		t.Fatalf("import-hinted call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestPython_BaseClassExtendsSynthesis(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py": pySvc,
		"app/sub.py": `from app.svc import Svc


class Sub(Svc):
    def extra(self):
        pass
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	sub := nodeByNameKind(t, g, "Sub", basetypes.KindType)
	svc := nodeByNameKind(t, g, "Svc", basetypes.KindType)
	e := edgeBetween(g, sub.ID, basetypes.EdgeExtends, svc.ID)
	if e == nil {
		t.Fatalf("extends edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, sub.ID))
	}
	assertASTProvenance(t, e, "python-types")
}

// self 限定的调用和 `self.x = Svc()` 字段在类内解析。
func TestPython_SelfAndFieldReceivers(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py": pySvc,
		"app/app.py": `from app.svc import Svc


class App:
    def __init__(self):
        self.worker = Svc()

    def direct(self):
        self.helper()

    def helper(self):
        self.worker.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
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
		t.Fatalf("self.worker.run() not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

func TestPython_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"app/svc.py": pySvc,
		"app/alt.py": `class Alt:
    def run(self):
        pass
`,
		"app/main.py": `from app.alt import Alt
from app.svc import Svc


def main():
    s = Svc()
    s = Alt()
    s.run()
`,
	})
	p := NewProvider(python.PythonSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	assertUntouched(t, g, caller.ID, "run", "python-types")
}
