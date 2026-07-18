package csharp

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/csharp"
)

func TestCSharpSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := CSharpSpec()
	if spec.ProviderName != "csharp-types" {
		t.Errorf("ProviderName = %q, want csharp-types", spec.ProviderName)
	}
	if spec.SelfName != "this" {
		t.Errorf("SelfName = %q, want this", spec.SelfName)
	}
}

func TestCSharpSupertypes_BaseList(t *testing.T) {
	t.Parallel()
	src := []byte(`class Impl : Svc, IGreeter {
    public void Greet() {}
}`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class_declaration" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_declaration found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 2 {
		t.Fatalf("supers = %d, want 2", len(supers))
	}
	// Base list doesn't distinguish class vs interface - Kind is empty
	if supers[0].Name != "Svc" {
		t.Errorf("supers[0].Name = %q, want Svc", supers[0].Name)
	}
	if supers[1].Name != "IGreeter" {
		t.Errorf("supers[1].Name = %q, want IGreeter", supers[1].Name)
	}
}

func TestCSharpSupertypes_InterfaceExtends(t *testing.T) {
	t.Parallel()
	src := []byte(`interface IDerived : IBase {
    void Foo();
}`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	root := tree.RootNode()
	var ifaceNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "interface_declaration" {
			ifaceNode = c
			break
		}
	}
	if ifaceNode == nil {
		t.Fatal("no interface_declaration found")
	}

	supers := spec.Supertypes(ifaceNode, src)
	if len(supers) != 1 {
		t.Fatalf("supers = %d, want 1", len(supers))
	}
	if supers[0].Name != "IBase" || supers[0].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[0] = %+v, want IBase/Extends", supers[0])
	}
}

func TestCSharpFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    private string name;
    public int Count { get; set; }
}`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class_declaration" {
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
	if fields[0].Name != "name" || fields[0].Type != "string" {
		t.Errorf("fields[0] = %+v, want name/string", fields[0])
	}
	if fields[1].Name != "Count" || fields[1].Type != "int" {
		t.Errorf("fields[1] = %+v, want Count/int", fields[1])
	}
}

func TestCSharpCall(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    void Bar() {
        obj.Run();
    }
}`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "invocation_expression" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no invocation_expression found")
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
	if method != "Run" {
		t.Errorf("method = %q, want Run", method)
	}
}

func TestCSharpNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    void Bar() {
        var s = new Svc();
    }
}`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	root := tree.RootNode()
	var newExpr *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || newExpr != nil {
			return
		}
		if n.Type() == "object_creation_expression" {
			newExpr = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if newExpr == nil {
		t.Fatal("no object_creation_expression found")
	}

	typ := spec.NewExprType(newExpr, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestCSharpImports(t *testing.T) {
	t.Parallel()
	src := []byte(`using System.Collections.Generic;
using Alias = System.Collections.List;
using static System.Math;
`)
	grammar := csharp.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := CSharpSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2 (static should be skipped); got: %v", len(imports), imports)
	}
	// using System.Collections.Generic; → local="Generic", path="System/Collections/Generic"
	if imports[0].Local != "Generic" || imports[0].Path != "System/Collections/Generic" {
		t.Errorf("imports[0] = %+v, want {Local:Generic Path:System/Collections/Generic}", imports[0])
	}
	// using Alias = System.Collections.List; → local="Alias", path="System/Collections/List"
	if imports[1].Local != "Alias" || imports[1].Path != "System/Collections/List" {
		t.Errorf("imports[1] = %+v, want {Local:Alias Path:System/Collections/List}", imports[1])
	}
}
