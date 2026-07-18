package kotlin

import (
	"testing"

	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/kotlin"
)

func TestKotlinSpec_ReturnsValidSpec(t *testing.T) {
	t.Parallel()
	spec := KotlinSpec()
	if spec.ProviderName != "kotlin-types" {
		t.Errorf("ProviderName = %q, want kotlin-types", spec.ProviderName)
	}
	if len(spec.Languages) != 1 || spec.Languages[0] != "kotlin" {
		t.Errorf("Languages = %v, want [kotlin]", spec.Languages)
	}
	if spec.SelfName != "this" {
		t.Errorf("SelfName = %q, want this", spec.SelfName)
	}
}

func TestKotlinSupertypes_ClassExtends(t *testing.T) {
	t.Parallel()
	src := []byte(`class Impl : Svc, IGreeter {
    fun greet() {}
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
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
		t.Fatalf("supers = %d, want 2; supers: %v", len(supers), supers)
	}
	if supers[0].Name != "Svc" {
		t.Errorf("supers[0].Name = %q, want Svc", supers[0].Name)
	}
	if supers[1].Name != "IGreeter" {
		t.Errorf("supers[1].Name = %q, want IGreeter", supers[1].Name)
	}
}

func TestKotlinFields(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    private val name: String = "hello"
    val count = 42
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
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
		t.Fatalf("fields = %d, want 2; fields: %v", len(fields), fields)
	}
	if fields[0].Name != "name" || fields[0].Type != "String" {
		t.Errorf("fields[0] = %+v, want name/String", fields[0])
	}
	if fields[1].Name != "count" {
		t.Errorf("fields[1].Name = %q, want count", fields[1].Name)
	}
}

func TestKotlinParams(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    fun bar(s: Svc, x: Int) {}
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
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

func TestKotlinCall(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    fun bar() {
        svc.run()
    }
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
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

func TestKotlinNewExprType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    fun bar() {
        val s = Svc()
    }
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
	root := tree.RootNode()
	var newExpr *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || newExpr != nil {
			return
		}
		if n.Type() == "call_expression" {
			// 只取构造调用（非 navigation_expression 的 call）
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

func TestKotlinImports(t *testing.T) {
	t.Parallel()
	src := []byte(`import com.example.Svc
import com.example.Util
`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2; got: %v", len(imports), imports)
	}
	if imports[0].Local != "Svc" || imports[0].Path != "com/example/Svc" {
		t.Errorf("imports[0] = %+v, want {Local:Svc Path:com/example/Svc}", imports[0])
	}
	if imports[1].Local != "Util" || imports[1].Path != "com/example/Util" {
		t.Errorf("imports[1] = %+v, want {Local:Util Path:com/example/Util}", imports[1])
	}
}

func TestKotlinFieldRef(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    fun bar() {
        this.worker.run()
    }
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
	root := tree.RootNode()
	var navNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || navNode != nil {
			return
		}
		if n.Type() == "navigation_expression" {
			// 取中间层级的 navigation_expression（this.worker），不取最外层（this.worker.run）
			if n.NamedChildCount() == 2 {
				first := n.NamedChild(0)
				if first != nil && (first.Type() == "simple_identifier" || first.Type() == "this_expression") && first.Content(src) == "this" {
					navNode = n
					return
				}
			}
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if navNode == nil {
		t.Fatal("no this.navigation_expression found")
	}

	name, ok := spec.FieldRef(navNode, src)
	if !ok {
		t.Fatal("FieldRef returned ok=false")
	}
	if name != "worker" {
		t.Errorf("FieldRef = %q, want worker", name)
	}
}

func TestKotlinReturnType(t *testing.T) {
	t.Parallel()
	src := []byte(`class Foo {
    fun greet(): String { return "hi" }
    fun bar() {}
}`)
	grammar := kotlin.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := KotlinSpec()
	root := tree.RootNode()
	var methods []*sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "function_declaration" {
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

	rt1 := spec.ReturnType(methods[0], src)
	if rt1 != "String" {
		t.Errorf("greet return type = %q, want String", rt1)
	}
	rt2 := spec.ReturnType(methods[1], src)
	if rt2 != "" {
		t.Errorf("bar return type = %q, want empty", rt2)
	}
}
