package swift

import (
	"testing"

	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/swift"
)

func TestSwiftSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := SwiftSpec()
	if spec.ProviderName != "swift-types" {
		t.Errorf("ProviderName = %q, want swift-types", spec.ProviderName)
	}
	if len(spec.Languages) != 1 || spec.Languages[0] != "swift" {
		t.Errorf("Languages = %v, want [swift]", spec.Languages)
	}
	if spec.SelfName != "self" {
		t.Errorf("SelfName = %q, want self", spec.SelfName)
	}
}

func TestSwiftSupertypes(t *testing.T) {
	t.Parallel()
	src := []byte(`class App: BaseClass, MyProtocol {
    func run() {}
}`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if root.NamedChild(i).Type() == "class_declaration" {
			classNode = root.NamedChild(i)
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_declaration found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 2 {
		t.Fatalf("supers = %d, want 2; supers: %v", len(supers), supers)
	}
	if supers[0].Name != "BaseClass" {
		t.Errorf("supers[0].Name = %q, want BaseClass", supers[0].Name)
	}
	if supers[1].Name != "MyProtocol" {
		t.Errorf("supers[1].Name = %q, want MyProtocol", supers[1].Name)
	}
}

func TestSwiftFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    let name: String = "hello"
    var count = 42
}`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if root.NamedChild(i).Type() == "class_declaration" {
			classNode = root.NamedChild(i)
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_declaration found")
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

func TestSwiftParams(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    func bar(s: Svc, x: Int) {}
}`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
	root := tree.RootNode()
	var methodNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || methodNode != nil {
			return
		}
		if n.Type() == "function_declaration" {
			methodNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if methodNode == nil {
		t.Fatal("no function_declaration found")
	}

	params := spec.Params(methodNode, src)
	if len(params) != 2 {
		t.Fatalf("params = %d, want 2", len(params))
	}
	if params[0].Name != "s" || params[0].Type != "Svc" {
		t.Errorf("params[0] = %+v, want s/Svc", params[0])
	}
	if params[1].Name != "x" || params[1].Type != "Int" {
		t.Errorf("params[1] = %+v, want x/Int", params[1])
	}
}

func TestSwiftCall(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    func bar() {
        svc.run()
    }
}`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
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
	if recv.Content(src) != "svc" {
		t.Errorf("recv = %q, want svc", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestSwiftNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    func bar() {
        let s = Svc()
    }
}`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
	root := tree.RootNode()
	var newExpr *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || newExpr != nil {
			return
		}
		if n.Type() == "call_expression" {
			hasNav := false
			for i := 0; i < int(n.NamedChildCount()); i++ {
				if n.NamedChild(i).Type() == "navigation_expression" {
					hasNav = true
					break
				}
			}
			if !hasNav {
				newExpr = n
				return
			}
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if newExpr == nil {
		t.Fatal("no constructor call_expression found")
	}

	typ := spec.NewExprType(newExpr, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestSwiftImports(t *testing.T) {
	t.Parallel()
	src := []byte(`import Foundation
import UIKit
`)
	grammar := swift.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := SwiftSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2; got: %v", len(imports), imports)
	}
	if imports[0].Local != "Foundation" || imports[0].Path != "Foundation" {
		t.Errorf("imports[0] = %+v, want {Local:Foundation Path:Foundation}", imports[0])
	}
	if imports[1].Local != "UIKit" || imports[1].Path != "UIKit" {
		t.Errorf("imports[1] = %+v, want {Local:UIKit Path:UIKit}", imports[1])
	}
}
