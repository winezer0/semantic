package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/lang/typescript"
	"go.uber.org/zap"
)

const tsSvc = `export class Svc {
  run(): void {
  }

  stop(): void {
  }
}
`

func TestTypeScript_DeclaredTypeResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts": tsSvc,
		"src/app.ts": `import { Svc } from "./svc";

export class App {
  handle(s: Svc): void {
    s.run();
  }
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "handle", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("annotated-param call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "typescript-types")
}

func TestTypeScript_ConstructorInferenceResolvesCall(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts": tsSvc,
		"src/app.ts": `import { Svc } from "./svc";

export function main(): void {
  const s = new Svc();
  s.run();
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, target.ID) == nil {
		t.Fatalf("constructor-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

// 两个同名类：相对导入提示必须选择正确的那个。
func TestTypeScript_ImportHintDisambiguates(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts":   tsSvc,
		"other/svc.ts": tsSvc,
		"src/app.ts": `import { Svc } from "./svc";

export function main(): void {
  const s = new Svc();
  s.run();
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	if len(callEdgesNamed(g, caller.ID, "run")) == 0 {
		t.Fatalf("import-hinted call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestTypeScript_ImplementsAndExtendsSynthesis(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts": tsSvc,
		"src/iface.ts": `export interface Greeter {
  greet(): void;
}
`,
		"src/impl.ts": `import { Greeter } from "./iface";
import { Svc } from "./svc";

export class Impl extends Svc implements Greeter {
  greet(): void {
  }
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	impl := nodeByNameKind(t, g, "Impl", basetypes.KindType)
	iface := nodeByNameKind(t, g, "Greeter", basetypes.KindInterface)
	svc := nodeByNameKind(t, g, "Svc", basetypes.KindType)
	if e := edgeBetween(g, impl.ID, basetypes.EdgeImplements, iface.ID); e == nil {
		t.Fatalf("implements edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	} else {
		assertASTProvenance(t, e, "typescript-types")
	}
	if e := edgeBetween(g, impl.ID, basetypes.EdgeExtends, svc.ID); e == nil {
		t.Fatalf("extends edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	} else {
		assertASTProvenance(t, e, "typescript-types")
	}
}

// this 限定的调用和类型化的类字段在类内解析。
func TestTypeScript_SelfAndFieldReceivers(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts": tsSvc,
		"src/app.ts": `import { Svc } from "./svc";

export class App {
  private worker: Svc = new Svc();

  direct(): void {
    this.helper();
  }

  helper(): void {
    this.worker.run();
  }
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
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
		t.Fatalf("this.worker.run() not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

// JavaScript 文件（无注解）仍然通过 JS 语法确定构造函数推断的接收者。
func TestTypeScript_JavaScriptConstructorInference(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.js": `export class Svc {
  run() {
  }
}
`,
		"src/app.js": `import { Svc } from "./svc";

export function main() {
  const s = new Svc();
  s.run();
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, caller.ID, target.ID) == nil {
		t.Fatalf("JS constructor-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
}

func TestTypeScript_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	g, dir := buildFixture(t, map[string]string{
		"src/svc.ts": tsSvc,
		"src/alt.ts": `export class Alt {
  run(): void {
  }
}
`,
		"src/app.ts": `import { Alt } from "./alt";
import { Svc } from "./svc";

export function main(): void {
  let s = new Svc();
  s = new Alt();
  s.run();
}
`,
	})
	p := NewProvider(typescript.TypeScriptSpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindFunction)
	assertUntouched(t, g, caller.ID, "run", "typescript-types")
}
