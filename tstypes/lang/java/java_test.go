package java

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/java"
)

func TestJavaSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := JavaSpec()
	if spec.ProviderName != "java-types" {
		t.Errorf("ProviderName = %q, want java-types", spec.ProviderName)
	}
	if len(spec.Languages) != 1 || spec.Languages[0] != "java" {
		t.Errorf("Languages = %v, want [java]", spec.Languages)
	}
	if spec.SelfName != "this" {
		t.Errorf("SelfName = %q, want this", spec.SelfName)
	}
}

func TestJavaSupertypes_ExtendsAndImplements(t *testing.T) {
	t.Parallel()
	src := []byte(`class Dog extends Animal implements Pet, Runnable {}`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	root := tree.RootNode()
	// Find class_declaration
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "class_declaration" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_declaration found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 3 {
		t.Fatalf("supers = %d, want 3; supers: %v", len(supers), supers)
	}
	// Animal extends
	if supers[0].Name != "Animal" || supers[0].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[0] = %+v, want Animal/Extends", supers[0])
	}
	// Pet implements
	if supers[1].Name != "Pet" || supers[1].Kind != basetypes.EdgeImplements {
		t.Errorf("supers[1] = %+v, want Pet/Implements", supers[1])
	}
	// Runnable implements
	if supers[2].Name != "Runnable" || supers[2].Kind != basetypes.EdgeImplements {
		t.Errorf("supers[2] = %+v, want Runnable/Implements", supers[2])
	}
}

func TestJavaFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
		private String name;
		public int count;
	}`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "class_declaration" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_declaration found")
	}

	fields := spec.Fields(classNode, src)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(fields))
	}
	if fields[0].Name != "name" || fields[0].Type != "String" {
		t.Errorf("fields[0] = %+v, want name/String", fields[0])
	}
	if fields[1].Name != "count" || fields[1].Type != "int" {
		t.Errorf("fields[1] = %+v, want count/int", fields[1])
	}
}

func TestJavaParams(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
		void bar(String x, int y) {}
	}`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	root := tree.RootNode()
	// Find method_declaration
	var methodNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "method_declaration" {
			methodNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if methodNode == nil {
		t.Fatal("no method_declaration found")
	}

	params := spec.Params(methodNode, src)
	if len(params) != 2 {
		t.Fatalf("params = %d, want 2", len(params))
	}
	if params[0].Name != "x" || params[0].Type != "String" {
		t.Errorf("params[0] = %+v, want x/String", params[0])
	}
	if params[1].Name != "y" || params[1].Type != "int" {
		t.Errorf("params[1] = %+v, want y/int", params[1])
	}
}

func TestJavaCall(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
		void bar() {
			obj.run();
		}
	}`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	root := tree.RootNode()
	// Find method_invocation
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "method_invocation" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no method_invocation found")
	}

	recv, method, ok := spec.Call(callNode, src)
	if !ok {
		t.Fatal("Call returned ok=false")
	}
	if recv == nil {
		t.Fatal("recv is nil")
	}
	if recv.Content(src) != "obj" {
		t.Errorf("recv = %q, want obj", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestJavaImports(t *testing.T) {
	t.Parallel()
	src := []byte(`import java.util.List;
import java.util.Map;
`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(imports))
	}
	if imports[0].Local != "List" || imports[0].Path != "java/util/List" {
		t.Errorf("imports[0] = %+v", imports[0])
	}
	if imports[1].Local != "Map" || imports[1].Path != "java/util/Map" {
		t.Errorf("imports[1] = %+v", imports[1])
	}
}

func TestJavaLocalBinding(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
		void bar() {
			String x = "hello";
			x = "world";
		}
	}`)
	grammar := java.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := JavaSpec()
	root := tree.RootNode()
	// Find local_variable_declaration
	var declNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || declNode != nil {
			return
		}
		if n.Type() == "local_variable_declaration" {
			declNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if declNode == nil {
		t.Fatal("no local_variable_declaration found")
	}

	lb, ok := spec.LocalBinding(declNode, src)
	if !ok {
		t.Fatal("LocalBinding returned ok=false")
	}
	if lb.Name != "x" || lb.DeclType != "String" {
		t.Errorf("lb = %+v, want name=x type=String", lb)
	}
}
