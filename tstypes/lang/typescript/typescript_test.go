package typescript

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/typescript"
)

func TestTypeScriptSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := TypeScriptSpec()
	if spec.ProviderName != "typescript-types" {
		t.Errorf("ProviderName = %q, want typescript-types", spec.ProviderName)
	}
	if spec.SelfName != "this" {
		t.Errorf("SelfName = %q, want this", spec.SelfName)
	}
}

func TestTypeScriptSupertypes(t *testing.T) {
	t.Parallel()
	src := []byte(`class Impl extends Svc implements Greeter {
  greet(): void {}
}`)
	grammar := typescript.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := TypeScriptSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "class_declaration" || c.Type() == "abstract_class_declaration" {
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

func TestTypeScriptFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
  name: string;
  count = 0;
}`)
	grammar := typescript.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := TypeScriptSpec()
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
	if len(fields) < 1 {
		t.Fatalf("fields = %d, want >= 1", len(fields))
	}
	if fields[0].Name != "name" || fields[0].Type != "string" {
		t.Errorf("fields[0] = %+v, want name/string", fields[0])
	}
}

func TestTypeScriptCall(t *testing.T) {
	t.Parallel()
	src := []byte(`function main() {
  obj.run();
}`)
	grammar := typescript.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := TypeScriptSpec()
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
	if recv.Content(src) != "obj" {
		t.Errorf("recv = %q, want obj", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestTypeScriptNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`function main() {
  const s = new Svc();
}`)
	grammar := typescript.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := TypeScriptSpec()
	root := tree.RootNode()
	var newExpr *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || newExpr != nil {
			return
		}
		if n.Type() == "new_expression" {
			newExpr = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if newExpr == nil {
		t.Fatal("no new_expression found")
	}

	typ := spec.NewExprType(newExpr, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestTypeScriptImports(t *testing.T) {
	t.Parallel()
	src := []byte(`import { Svc } from "./svc";
import App from "./app";
`)
	grammar := typescript.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := TypeScriptSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(imports))
	}
	// Named import
	if imports[0].Local != "Svc" || imports[0].Path != "./svc" {
		t.Errorf("imports[0] = %+v", imports[0])
	}
	// Default import
	if imports[1].Local != "App" || imports[1].Path != "./app" {
		t.Errorf("imports[1] = %+v", imports[1])
	}
}
