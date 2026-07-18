package ruby

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/ruby"
)

func TestRubySpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := RubySpec()
	if spec.ProviderName != "ruby-types" {
		t.Errorf("ProviderName = %q, want ruby-types", spec.ProviderName)
	}
	if spec.SelfName != "self" {
		t.Errorf("SelfName = %q, want self", spec.SelfName)
	}
	// Ruby has no imports
	if spec.Imports != nil {
		t.Errorf("Imports should be nil for Ruby")
	}
}

func TestRubySupertypes_Extends(t *testing.T) {
	t.Parallel()
	src := []byte(`class Sub < Svc
  def extra; end
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 1 {
		t.Fatalf("supers = %d, want 1", len(supers))
	}
	if supers[0].Name != "Svc" || supers[0].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[0] = %+v, want Svc/Extends", supers[0])
	}
}

func TestRubySupertypes_IncludeModule(t *testing.T) {
	t.Parallel()
	src := []byte(`class Impl
  include Greeter
  def extra; end
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 1 {
		t.Fatalf("supers = %d, want 1", len(supers))
	}
	if supers[0].Name != "Greeter" || supers[0].Kind != basetypes.EdgeImplements {
		t.Errorf("supers[0] = %+v, want Greeter/Implements", supers[0])
	}
}

func TestRubyNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`def main
  s = Svc.new
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "call" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no call found")
	}

	typ := spec.NewExprType(callNode, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestRubyCall(t *testing.T) {
	t.Parallel()
	src := []byte(`def main
  s.run
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "call" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no call found")
	}

	recv, method, ok := spec.Call(callNode, src)
	if !ok {
		t.Fatal("Call returned ok=false")
	}
	if recv == nil {
		t.Fatal("recv is nil")
	}
	if recv.Content(src) != "s" {
		t.Errorf("recv = %q, want s", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestRubyCall_NewIsFiltered(t *testing.T) {
	t.Parallel()
	src := []byte(`def main
  s = Svc.new
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "call" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no call found")
	}

	// "new" calls should be filtered by Call (handled by NewExprType instead)
	_, _, ok := spec.Call(callNode, src)
	if ok {
		t.Error("Call should return ok=false for .new calls")
	}
}

func TestRubyFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class App
  def initialize
    @worker = Svc.new
  end
end
`)
	grammar := ruby.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RubySpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class found")
	}

	fields := spec.Fields(classNode, src)
	if len(fields) != 1 {
		t.Fatalf("fields = %d, want 1", len(fields))
	}
	if fields[0].Name != "@worker" || fields[0].Type != "Svc" {
		t.Errorf("fields[0] = %+v, want @worker/Svc", fields[0])
	}
}
