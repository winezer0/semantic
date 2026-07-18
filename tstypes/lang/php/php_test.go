package php

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/php"
)

func TestPhpSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := PhpSpec()
	if spec.ProviderName != "php-types" {
		t.Errorf("ProviderName = %q, want php-types", spec.ProviderName)
	}
	if spec.SelfName != "$this" {
		t.Errorf("SelfName = %q, want $this", spec.SelfName)
	}
}

func TestPhpSupertypes_ExtendsAndImplements(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Impl extends Svc implements Greeter {
    public function greet(): void {}
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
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
	if supers[0].Name != "Svc" || supers[0].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[0] = %+v, want Svc/Extends", supers[0])
	}
	if supers[1].Name != "Greeter" || supers[1].Kind != basetypes.EdgeImplements {
		t.Errorf("supers[1] = %+v, want Greeter/Implements", supers[1])
	}
}

func TestPhpFields(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    private string $name;
    public int $count = 0;
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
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
	if fields[1].Name != "count" || fields[1].Type != "int" {
		t.Errorf("fields[1] = %+v, want count/int", fields[1])
	}
}

func TestPhpParams(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    public function bar(string $x, int $y): void {}
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
	root := tree.RootNode()
	var methodNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || methodNode != nil {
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
	if params[0].Name != "x" || params[0].Type != "string" {
		t.Errorf("params[0] = %+v, want x/string", params[0])
	}
	if params[1].Name != "y" || params[1].Type != "int" {
		t.Errorf("params[1] = %+v, want y/int", params[1])
	}
}

func TestPhpCall(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    public function bar(): void {
        $this->helper();
    }
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "member_call_expression" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no member_call_expression found")
	}

	recv, method, ok := spec.Call(callNode, src)
	if !ok {
		t.Fatal("Call returned ok=false")
	}
	if recv == nil {
		t.Fatal("recv is nil")
	}
	if recv.Content(src) != "$this" {
		t.Errorf("recv = %q, want $this", recv.Content(src))
	}
	if method != "helper" {
		t.Errorf("method = %q, want helper", method)
	}
}

func TestPhpNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    public function bar(): void {
        $s = new Svc();
    }
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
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

func TestPhpImports(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
use App\Models\User;
use App\Services\{Foo, Bar};
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) < 2 {
		t.Fatalf("imports = %d, want >= 2", len(imports))
	}
	// Simple use
	if imports[0].Local != "User" || imports[0].Path != "App/Models/User" {
		t.Errorf("imports[0] = %+v", imports[0])
	}
}

func TestPhpReturnType(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    public function bar(): string {
        return "ok";
    }
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
	root := tree.RootNode()
	var methodNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || methodNode != nil {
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

	rt := spec.ReturnType(methodNode, src)
	if rt != "string" {
		t.Errorf("ReturnType = %q, want string", rt)
	}
}

func TestPhpFieldRef(t *testing.T) {
	t.Parallel()
	src := []byte(`<?php
class Foo {
    public function bar(): void {
        $this->name;
    }
}
`)
	grammar := php.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PhpSpec()
	root := tree.RootNode()
	var accessNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || accessNode != nil {
			return
		}
		if n.Type() == "member_access_expression" {
			accessNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if accessNode == nil {
		t.Fatal("no member_access_expression found")
	}

	field, ok := spec.FieldRef(accessNode, src)
	if !ok {
		t.Fatal("FieldRef returned ok=false")
	}
	if field != "name" {
		t.Errorf("FieldRef = %q, want name", field)
	}
}
