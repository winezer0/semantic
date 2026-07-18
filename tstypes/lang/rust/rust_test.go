package rust

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/rust"
)

func TestRustSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := RustSpec()
	if spec.ProviderName != "rust-types" {
		t.Errorf("ProviderName = %q, want rust-types", spec.ProviderName)
	}
	if spec.SelfName != "self" {
		t.Errorf("SelfName = %q, want self", spec.SelfName)
	}
}

func TestRustSupertypes_ImplTrait(t *testing.T) {
	t.Parallel()
	src := []byte(`impl Greeter for Widget {
    fn greet(&self) {}
}`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	root := tree.RootNode()
	var implNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "impl_item" {
			implNode = c
			break
		}
	}
	if implNode == nil {
		t.Fatal("no impl_item found")
	}

	supers := spec.Supertypes(implNode, src)
	if len(supers) != 1 {
		t.Fatalf("supers = %d, want 1", len(supers))
	}
	if supers[0].Name != "Greeter" || supers[0].Kind != basetypes.EdgeImplements {
		t.Errorf("supers[0] = %+v, want Greeter/Implements", supers[0])
	}
}

func TestRustTypeDeclName_ImplItem(t *testing.T) {
	t.Parallel()
	src := []byte(`impl MyStruct {
    fn new() -> Self { Self {} }
}`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	root := tree.RootNode()
	var implNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "impl_item" {
			implNode = c
			break
		}
	}
	if implNode == nil {
		t.Fatal("no impl_item found")
	}

	name := spec.TypeDeclName(implNode, src)
	if name != "MyStruct" {
		t.Errorf("TypeDeclName = %q, want MyStruct", name)
	}
}

func TestRustFields(t *testing.T) {
	t.Parallel()
	src := []byte(`struct Foo {
    name: String,
    count: u32,
}`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	root := tree.RootNode()
	var structNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "struct_item" {
			structNode = c
			break
		}
	}
	if structNode == nil {
		t.Fatal("no struct_item found")
	}

	fields := spec.Fields(structNode, src)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(fields))
	}
	if fields[0].Name != "name" || fields[0].Type != "String" {
		t.Errorf("fields[0] = %+v, want name/String", fields[0])
	}
	if fields[1].Name != "count" || fields[1].Type != "u32" {
		t.Errorf("fields[1] = %+v, want count/u32", fields[1])
	}
}

func TestRustNewExprType_StructExpression(t *testing.T) {
	t.Parallel()
	src := []byte(`fn main() {
    let s = Svc { count: 0 };
}`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	root := tree.RootNode()
	var structExpr *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || structExpr != nil {
			return
		}
		if n.Type() == "struct_expression" {
			structExpr = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if structExpr == nil {
		t.Fatal("no struct_expression found")
	}

	typ := spec.NewExprType(structExpr, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestRustCall(t *testing.T) {
	t.Parallel()
	src := []byte(`fn main() {
    s.run();
}`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "call_expression" {
			callNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no call_expression found")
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

func TestRustImports(t *testing.T) {
	t.Parallel()
	src := []byte(`use crate::engine::Svc;
use crate::greeter::Greeter;
`)
	grammar := rust.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := RustSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(imports))
	}
	if imports[0].Local != "Svc" {
		t.Errorf("imports[0].Local = %q, want Svc", imports[0].Local)
	}
	if imports[1].Local != "Greeter" {
		t.Errorf("imports[1].Local = %q, want Greeter", imports[1].Local)
	}
}
