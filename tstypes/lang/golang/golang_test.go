package golang

import (
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/prequery"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/golang"
	"github.com/winezer0/semantic/tstypes/langspec"
)

	func TestGoSpec_ReturnsValidSpec(t *testing.T) {
		spec := GoSpec()
		if spec.ProviderName != "go-types" {
			t.Errorf("ProviderName = %q, want go-types", spec.ProviderName)
		}
		if len(spec.Languages) != 1 || spec.Languages[0] != "go" {
			t.Errorf("Languages = %v, want [go]", spec.Languages)
		}
	}

func TestGoFields(t *testing.T) {
	src := []byte(`type Foo struct {
    Name string
    count int
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var typeSpec *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "type_declaration" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				if c.NamedChild(j).Type() == "type_spec" {
					typeSpec = c.NamedChild(j)
					break
				}
			}
		}
	}
	if typeSpec == nil {
		t.Fatal("no type_spec found")
	}

	fields := spec.Fields(typeSpec, src)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2; fields: %v", len(fields), fields)
	}
	if fields[0].Name != "Name" || fields[0].Type != "string" {
		t.Errorf("fields[0] = %+v, want Name/string", fields[0])
	}
	if fields[1].Name != "count" || fields[1].Type != "int" {
		t.Errorf("fields[1] = %+v, want count/int", fields[1])
	}
}

func TestGoParams(t *testing.T) {
	src := []byte(`func handle(s *Svc, x int) {}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var funcNode *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		if root.NamedChild(i).Type() == "function_declaration" {
			funcNode = root.NamedChild(i)
			break
		}
	}
	if funcNode == nil {
		t.Fatal("no function_declaration found")
	}

	params := spec.Params(funcNode, src)
	if len(params) != 2 {
		t.Fatalf("params = %d, want 2", len(params))
	}
	if params[0].Name != "s" || params[0].Type != "*Svc" {
		t.Errorf("params[0] = %+v, want s/*Svc", params[0])
	}
	if params[1].Name != "x" || params[1].Type != "int" {
		t.Errorf("params[1] = %+v, want x/int", params[1])
	}
}

func TestGoCall(t *testing.T) {
	src := []byte(`func main() {
    s.Run()
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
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
	if method != "Run" {
		t.Errorf("method = %q, want Run", method)
	}
}

func TestGoNewExprType_CompositeLiteral(t *testing.T) {
	src := []byte(`func main() {
    s := &Svc{}
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var literalNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || literalNode != nil {
			return
		}
		if n.Type() == "composite_literal" {
			literalNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if literalNode == nil {
		t.Fatal("no composite_literal found")
	}

	typ := spec.NewExprType(literalNode, src)
	if typ != "Svc" {
		t.Errorf("NewExprType = %q, want Svc", typ)
	}
}

func TestGoNewExprType_FactoryCall(t *testing.T) {
	src := []byte(`func main() {
    s := NewSvc()
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var callNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || callNode != nil {
			return
		}
		if n.Type() == "call_expression" {
			hasSelector := false
			for i := 0; i < int(n.NamedChildCount()); i++ {
				if n.NamedChild(i).Type() == "selector_expression" {
					hasSelector = true
					break
				}
			}
			if !hasSelector {
				callNode = n
				return
			}
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if callNode == nil {
		t.Fatal("no factory call_expression found")
	}

	typ := spec.NewExprType(callNode, src)
	if typ != "NewSvc" {
		t.Errorf("NewExprType = %q, want NewSvc", typ)
	}
}

func TestGoImports(t *testing.T) {
	src := []byte(`import "os"
import "fmt"
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	imports := spec.Imports(tree.RootNode(), src)
	if len(imports) != 2 {
		t.Fatalf("imports = %d, want 2; got: %v", len(imports), imports)
	}
	if imports[0].Local != "os" || imports[0].Path != "os" {
		t.Errorf("imports[0] = %+v, want {Local:os Path:os}", imports[0])
	}
	if imports[1].Local != "fmt" || imports[1].Path != "fmt" {
		t.Errorf("imports[1] = %+v, want {Local:fmt Path:fmt}", imports[1])
	}
}

func TestGoLocalBinding(t *testing.T) {
	src := []byte(`func main() {
    s := NewSvc()
    x = 42
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var shortDecl *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "short_var_declaration" && shortDecl == nil {
			shortDecl = n
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if shortDecl == nil {
		t.Fatal("no short_var_declaration found")
	}

	lb, ok := spec.LocalBinding(shortDecl, src)
	if !ok {
		t.Fatal("LocalBinding returned ok=false")
	}
	if lb.Name != "s" {
		t.Errorf("LocalBinding.Name = %q, want s", lb.Name)
	}
}

func TestGoLocalBinding_VarDecl(t *testing.T) {
	src := []byte(`func main() {
    var runner iface.VulnRunner = cmd_exec.InterfaceImpl{}
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var varDecl *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "var_declaration" && varDecl == nil {
			varDecl = n
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if varDecl == nil {
		t.Fatal("no var_declaration found")
	}

	lb, ok := spec.LocalBinding(varDecl, src)
	if !ok {
		t.Fatal("LocalBinding returned ok=false for var_declaration")
	}
	if lb.Name != "runner" {
		t.Errorf("LocalBinding.Name = %q, want runner", lb.Name)
	}
	if lb.DeclType != "VulnRunner" {
		t.Errorf("LocalBinding.DeclType = %q, want VulnRunner", lb.DeclType)
	}
}

func TestGoNewExprType_QualifiedComposite(t *testing.T) {
	src := []byte(`func main() {
    child := common.VulnChild{}
}`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var literalNode *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil || literalNode != nil {
			return
		}
		if n.Type() == "composite_literal" {
			literalNode = n
			return
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if literalNode == nil {
		t.Fatal("no composite_literal found")
	}

	typ := spec.NewExprType(literalNode, src)
	if typ != "VulnChild" {
		t.Errorf("NewExprType = %q, want VulnChild", typ)
	}
}

// TestGoSupertypes_StructEmbedding 测试结构体嵌入(匿名)字段检测
// Go嵌入语法: type Child struct { Parent } → Child composes Parent
func TestGoSupertypes_StructEmbedding(t *testing.T) {
	src := []byte(`package example
type VulnParent struct{}
type VulnChild struct {
	VulnParent
}
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var childSpec *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "type_declaration" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				ts := c.NamedChild(j)
				if ts.Type() == "type_spec" {
					if name := langspec.FieldText(ts, "name", src); name == "VulnChild" {
						childSpec = ts
					}
				}
			}
		}
	}
	if childSpec == nil {
		t.Fatal("no type_spec for VulnChild found")
	}

	refs := spec.Supertypes(childSpec, src)
	if len(refs) != 1 {
		t.Fatalf("supertypes = %d, want 1; refs: %+v", len(refs), refs)
	}
	if refs[0].Name != "VulnParent" {
		t.Errorf("Name = %q, want VulnParent", refs[0].Name)
	}
	if refs[0].Kind != basetypes.EdgeComposes {
		t.Errorf("Kind = %q, want composes", refs[0].Kind)
	}
}

// TestGoSupertypes_NoEmbedding 测试普通字段不产生 SuperRef
func TestGoSupertypes_NoEmbedding(t *testing.T) {
	src := []byte(`package example
type Foo struct {
	Name string
	count int
}
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var fooSpec *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "type_declaration" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				ts := c.NamedChild(j)
				if ts.Type() == "type_spec" {
					if name := langspec.FieldText(ts, "name", src); name == "Foo" {
						fooSpec = ts
					}
				}
			}
		}
	}
	if fooSpec == nil {
		t.Fatal("no type_spec for Foo found")
	}

	refs := spec.Supertypes(fooSpec, src)
	if len(refs) != 0 {
		t.Errorf("supertypes = %d, want 0; refs: %+v", len(refs), refs)
	}
}

// TestGoSupertypes_InterfaceType 测试接口类型不产生 SuperRef
func TestGoSupertypes_InterfaceType(t *testing.T) {
	src := []byte(`package example
type VulnRunner interface {
	Run(string) string
}
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var ifaceSpec *sitter.Node
	for i := 0; i < int(root.NamedChildCount()); i++ {
		c := root.NamedChild(i)
		if c.Type() == "type_declaration" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				ts := c.NamedChild(j)
				if ts.Type() == "type_spec" {
					if name := langspec.FieldText(ts, "name", src); name == "VulnRunner" {
						ifaceSpec = ts
					}
				}
			}
		}
	}
	if ifaceSpec == nil {
		t.Fatal("no type_spec for VulnRunner found")
	}

	refs := spec.Supertypes(ifaceSpec, src)
	if len(refs) != 0 {
		t.Errorf("supertypes = %d, want 0; refs: %+v", len(refs), refs)
	}
}

// TestGoLocalBinding_CompositeLiteral 测试 short_var_declaration 从 composite literal 提取 DeclType
func TestGoLocalBinding_CompositeLiteral(t *testing.T) {
	src := []byte(`func main() {
	child := VulnChild{}
}
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var shortDecl *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "short_var_declaration" && shortDecl == nil {
			shortDecl = n
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if shortDecl == nil {
		t.Fatal("no short_var_declaration found")
	}

	lb, ok := spec.LocalBinding(shortDecl, src)
	if !ok {
		t.Fatal("LocalBinding returned ok=false")
	}
	if lb.Name != "child" {
		t.Errorf("Name = %q, want child", lb.Name)
	}
	if lb.DeclType != "VulnChild" {
		t.Errorf("DeclType = %q, want VulnChild", lb.DeclType)
	}
}

// TestGoLocalBinding_QualifiedComposite 测试 short_var_declaration 从带包前缀的 composite literal 提取 DeclType
func TestGoLocalBinding_QualifiedComposite(t *testing.T) {
	src := []byte(`func main() {
	runner := cmd_exec.InterfaceImpl{}
}
`)
	grammar := golang.GetLanguage()
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()

	spec := GoSpec()
	root := tree.RootNode()
	var shortDecl *sitter.Node
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "short_var_declaration" && shortDecl == nil {
			shortDecl = n
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			visit(n.NamedChild(i))
		}
	}
	visit(root)
	if shortDecl == nil {
		t.Fatal("no short_var_declaration found")
	}

	lb, ok := spec.LocalBinding(shortDecl, src)
	if !ok {
		t.Fatal("LocalBinding returned ok=false")
	}
	if lb.Name != "runner" {
		t.Errorf("Name = %q, want runner", lb.Name)
	}
	if lb.DeclType != "InterfaceImpl" {
		t.Errorf("DeclType = %q, want InterfaceImpl (package prefix stripped)", lb.DeclType)
	}
}
