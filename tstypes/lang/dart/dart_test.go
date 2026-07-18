package dart

import (
	"testing"

	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/dart"
)

func TestDartSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := DartSpec()
	if spec.ProviderName != "dart-types" {
		t.Errorf("ProviderName = %q, want dart-types", spec.ProviderName)
	}
	if len(spec.Languages) != 1 || spec.Languages[0] != "dart" {
		t.Errorf("Languages = %v, want [dart]", spec.Languages)
	}
}

func TestDartFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  final String name = "hello";
  final count = 42;
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if root.NamedChild(i).Type() == "class_definition" {
			classNode = root.NamedChild(i)
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_definition found")
	}

	fields := spec.Fields(classNode, src)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2; fields: %v", len(fields), fields)
	}
	if fields[0].Name != "name" || fields[0].Type != "String" {
		t.Errorf("fields[0] = %+v, want name/String", fields[0])
	}
	if fields[1].Name != "count" {
		t.Errorf("fields[1].Name = %q, want count", fields[1].Name)
	}
}

func TestDartParams(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  void bar(String s, int x) {}
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var methodNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || methodNode != nil {
			return
		}
		if n.Type() == "method_signature" {
			methodNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if methodNode == nil {
		t.Fatal("no method_signature found")
	}

	params := spec.Params(methodNode, src)
	if len(params) != 2 {
		t.Fatalf("params = %d, want 2", len(params))
	}
	if params[0].Name != "s" || params[0].Type != "String" {
		t.Errorf("params[0] = %+v, want s/String", params[0])
	}
	if params[1].Name != "x" || params[1].Type != "int" {
		t.Errorf("params[1] = %+v, want x/int", params[1])
	}
}

func TestDartCall(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  void bar() {
    svc.run();
  }
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "expression_statement" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no expression_statement found")
	}

	recv, method, ok := spec.Call(callNode, src)
	if !ok {
		t.Fatal("Call returned ok=false")
	}
	if recv == nil {
		t.Fatal("recv is nil")
	}
	if recv.Content(src) != "svc" {
		t.Errorf("recv = %q, want svc", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestDartNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  void bar() {
    var s = Svc();
  }
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var initNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || initNode != nil {
			return
		}
		if n.Type() == "initialized_variable_definition" {
			initNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if initNode == nil {
		t.Fatal("no initialized_variable_definition found")
	}

	typ := spec.NewExprType(initNode, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestDartSupertypes(t *testing.T) {
	t.Parallel()
	src := []byte(`class Impl extends Base implements IFace {
  void run() {}
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if root.NamedChild(i).Type() == "class_definition" {
			classNode = root.NamedChild(i)
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_definition found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 2 {
		t.Fatalf("supers = %d, want 2; supers: %v", len(supers), supers)
	}
	if supers[0].Name != "Base" {
		t.Errorf("supers[0].Name = %q, want Base", supers[0].Name)
	}
	if supers[1].Name != "IFace" {
		t.Errorf("supers[1].Name = %q, want IFace", supers[1].Name)
	}
}

func TestDartReturnType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  String greet() { return "hi"; }
  void bar() {}
}`)
	grammar := dart.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := DartSpec()
	root := tree.RootNode()
	var methods []*sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "method_signature" {
			methods = append(methods, n)
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if len(methods) != 2 {
		t.Fatalf("found %d methods, want 2", len(methods))
	}
	rt := spec.ReturnType(methods[0], src)
	if rt != "String" {
		t.Errorf("greet return type = %q, want String", rt)
	}
	rt2 := spec.ReturnType(methods[1], src)
	if rt2 != "void" {
		t.Errorf("bar return type = %q, want void", rt2)
	}
}
