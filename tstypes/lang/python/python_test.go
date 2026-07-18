package python

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/python"
)

func TestPythonSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := PythonSpec()
	if spec.ProviderName != "python-types" {
		t.Errorf("ProviderName = %q, want python-types", spec.ProviderName)
	}
	if spec.SelfName != "self" {
		t.Errorf("SelfName = %q, want self", spec.SelfName)
	}
}

func TestPythonSupertypes(t *testing.T) {
	t.Parallel()
	src := []byte(`class Dog(Animal, Pet):
    pass
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "class_definition" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_definition found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 2 {
		t.Fatalf("supers = %d, want 2", len(supers))
	}
	if supers[0].Name != "Animal" || supers[0].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[0] = %+v, want Animal/Extends", supers[0])
	}
	if supers[1].Name != "Pet" || supers[1].Kind != basetypes.EdgeExtends {
		t.Errorf("supers[1] = %+v, want Pet/Extends", supers[1])
	}
}

func TestPythonFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo:
    name = "test"

    def __init__(self):
        self.worker = Svc()
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "class_definition" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_definition found")
	}

	fields := spec.Fields(classNode, src)
	// Should find "name" (class-level) and "worker" (self.x inside __init__ with constructor)
	if len(fields) < 1 {
		t.Fatalf("fields = %d, want >= 1", len(fields))
	}
	// Check that self.worker is found with type Svc
	found := false
	for _, f := range fields {
		if f.Name == "worker" && f.Type == "Svc" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("self.worker/Svc field not found in fields: %v", fields)
	}
}

func TestPythonCall(t *testing.T) {
	t.Parallel()
	src := []byte(`def main():
    obj.run()
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	root := tree.RootNode()
	// Find call -> attribute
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
	if recv.Content(src) != "obj" {
		t.Errorf("recv = %q, want obj", recv.Content(src))
	}
	if method != "run" {
		t.Errorf("method = %q, want run", method)
	}
}

func TestPythonNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`def main():
    s = Svc()
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	root := tree.RootNode()
	// Find the call node for Svc()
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

func TestPythonImports(t *testing.T) {
	t.Parallel()
	src := []byte(`from app.svc import Svc
from app.util import helper as h
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2", len(imports))
	}
	if imports[0].Local != "Svc" || imports[0].Path != "app/svc" {
		t.Errorf("imports[0] = %+v", imports[0])
	}
	if imports[1].Local != "h" || imports[1].Path != "app/util" {
		t.Errorf("imports[1] = %+v", imports[1])
	}
}

func TestPythonSupertypes_FiltersObject(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo(object):
    pass
`)
	grammar := python.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := PythonSpec()
	root := tree.RootNode()
	var classNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if c := root.NamedChild(i); c.Type() == "class_definition" {
			classNode = c
			break
		}
	}
	if classNode == nil {
		t.Fatal("no class_definition found")
	}

	supers := spec.Supertypes(classNode, src)
	if len(supers) != 0 {
		t.Errorf("supers = %d, want 0 (object filtered); supers: %v", len(supers), supers)
	}
}
