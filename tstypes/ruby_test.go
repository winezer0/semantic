package tstypes

import (
	"context"
	"testing"

	"github.com/winezer0/parser/memstore"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/tstypes/lang/ruby"
	"go.uber.org/zap"
)

func skipIfRubyMissing(t *testing.T) {
	t.Helper()
	reg := tsmgr.NewRegistry()
	reg.RegisterAll()
	if _, ok := reg.DetectLanguage("test.rb"); !ok {
		t.Skip("Ruby extractor not available")
	}
}

const rubySvc = `class Svc
  def run
  end

  def stop
  end
end
`

// Ruby 没有注解也没有名称绑定导入——构造函数推断加上仓库唯一名称解析处理跨文件情况。
func TestRuby_ConstructorInferenceResolvesCrossFile(t *testing.T) {
	t.Parallel()
	skipIfRubyMissing(t)
	g, dir := buildFixture(t, map[string]string{
		"lib/svc.rb": rubySvc,
		"lib/app.rb": `class App
  def main
    s = Svc.new
    s.run
  end
end
`,
	})
	p := NewProvider(ruby.RubySpec(), zap.NewNop())
	res, err := p.Enrich(context.Background(), g, dir)
	if err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	e := callEdgeTo(g, caller.ID, target.ID)
	if e == nil {
		t.Fatalf("constructor-inferred call not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, caller.ID))
	}
	assertASTProvenance(t, e, "ruby-types")
	if res.EdgesConfirmed+res.EdgesAdded == 0 {
		t.Errorf("result reported no edge work: %+v", res)
	}
}

// self 限定的调用和 `@ivar = Const.new` 接收者在类内解析。
func TestRuby_SelfAndIvarReceivers(t *testing.T) {
	t.Parallel()
	skipIfRubyMissing(t)
	g, dir := buildFixture(t, map[string]string{
		"lib/svc.rb": rubySvc,
		"lib/app.rb": `class App
  def initialize
    @worker = Svc.new
  end

  def direct
    self.helper
  end

  def helper
    @worker.run
  end
end
`,
	})
	p := NewProvider(ruby.RubySpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	direct := nodeByNameKind(t, g, "direct", basetypes.KindMethod)
	helper := nodeByNameKind(t, g, "helper", basetypes.KindMethod)
	if callEdgeTo(g, direct.ID, helper.ID) == nil {
		t.Fatalf("self.helper not resolved; edges: %v", memstore.MustReadOutEdges(context.Background(), g, direct.ID))
	}
	run := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	if callEdgeTo(g, helper.ID, run.ID) == nil {
		t.Fatalf("@worker.run not resolved through ivar type; edges: %v", memstore.MustReadOutEdges(context.Background(), g, helper.ID))
	}
}

func TestRuby_SuperclassExtendsSynthesis(t *testing.T) {
	t.Parallel()
	skipIfRubyMissing(t)
	g, dir := buildFixture(t, map[string]string{
		"lib/svc.rb": rubySvc,
		"lib/sub.rb": `class Sub < Svc
  def extra
  end
end
`,
	})
	p := NewProvider(ruby.RubySpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	sub := nodeByNameKind(t, g, "Sub", basetypes.KindType)
	svc := nodeByNameKind(t, g, "Svc", basetypes.KindType)
	e := edgeBetween(g, sub.ID, basetypes.EdgeExtends, svc.ID)
	if e == nil {
		t.Fatalf("extends edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, sub.ID))
	}
	assertASTProvenance(t, e, "ruby-types")
}

// `include M` 混入一个模块——模块索引为包节点，引擎仍然基于它建立 implements 边。
func TestRuby_IncludeModuleImplementsSynthesis(t *testing.T) {
	t.Parallel()
	skipIfRubyMissing(t)
	g, dir := buildFixture(t, map[string]string{
		"lib/greeter.rb": `module Greeter
  def greet
  end
end
`,
		"lib/impl.rb": `class Impl
  include Greeter

  def extra
  end
end
`,
	})
	p := NewProvider(ruby.RubySpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	impl := nodeByNameKind(t, g, "Impl", basetypes.KindType)
	mod := nodeByNameKind(t, g, "Greeter", basetypes.KindPackage)
	e := edgeBetween(g, impl.ID, basetypes.EdgeImplements, mod.ID)
	if e == nil {
		t.Fatalf("implements edge missing; edges: %v", memstore.MustReadOutEdges(context.Background(), g, impl.ID))
	}
	assertASTProvenance(t, e, "ruby-types")
}

func TestRuby_AmbiguousReceiverStaysUntouched(t *testing.T) {
	t.Parallel()
	skipIfRubyMissing(t)
	g, dir := buildFixture(t, map[string]string{
		"lib/svc.rb": rubySvc,
		"lib/alt.rb": `class Alt
  def run
  end
end
`,
		"lib/app.rb": `class App
  def main
    s = Svc.new
    s = Alt.new
    s.run
  end
end
`,
	})
	p := NewProvider(ruby.RubySpec(), zap.NewNop())
	if _, err := p.Enrich(context.Background(), g, dir); err != nil {
		t.Fatal(err)
	}
	caller := nodeByNameKind(t, g, "main", basetypes.KindMethod)
	assertUntouched(t, g, caller.ID, "run", "ruby-types")
}
