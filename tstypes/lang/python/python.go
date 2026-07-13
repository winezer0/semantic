package python

import (
	"strings"
	"unicode"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/python"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func PythonSpec() *langspec.LangSpec {
	grammar := python.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "python-types",
		Languages:    []string{"python"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_definition": true,
		},
		FuncDeclTypes: map[string]bool{
			"function_definition": true,
		},
		SelfName:     "self",
		TypeDeclName: langspec.NameField,
		Supertypes:   pySupertypes,
		Fields:       pyFields,
		Params:       pyParams,
		ReturnType: func(fn *sitter.Node, src []byte) string {
			return langspec.FieldText(fn, "return_type", src)
		},
		LocalBinding: pyLocalBinding,
		Call:         pyCall,
		NewExprType:  pyNewExprType,
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "attribute" {
				return "", false
			}
			obj := n.ChildByFieldName("object")
			if obj == nil || obj.Type() != "identifier" || obj.Content(src) != "self" {
				return "", false
			}
			return langspec.FieldText(n, "attribute", src), true
		},
		Imports: pyImports,
	}
}

// pySupertypes 解析Python类定义的父类列表，提取继承关系
func pySupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	supers := n.ChildByFieldName("superclasses")
	if supers == nil {
		return nil
	}
	var out []langspec.SuperRef
	langspec.ForEachNamedChild(supers, func(c *sitter.Node) {
		switch c.Type() {
		case "identifier", "attribute":
			name := c.Content(src)
			bare := name
			if i := strings.LastIndex(bare, "."); i >= 0 {
				bare = bare[i+1:]
			}
			if bare == "object" {
				return
			}
			out = append(out, langspec.SuperRef{Name: name, Kind: basetypes.EdgeExtends, Line: langspec.NodeLine(c)})
		}
	})
	return out
}

// pyFields 从Python类定义中提取字段，包括顶层赋值和self.xxx赋值
func pyFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	var visit func(node *sitter.Node, selfOnly bool)
	visit = func(node *sitter.Node, selfOnly bool) {
		if node == nil {
			return
		}
		if node.Type() == "class_definition" {
			return
		}
		if node.Type() == "assignment" {
			left := node.ChildByFieldName("left")
			typ := langspec.FieldText(node, "type", src)
			if typ == "" {
				if right := node.ChildByFieldName("right"); right != nil {
					typ = pyNewExprType(right, src)
				}
			}
			if left != nil && typ != "" {
				switch left.Type() {
				case "identifier":
					if !selfOnly {
						out = append(out, langspec.Binding{Name: left.Content(src), Type: typ, Line: langspec.NodeLine(left)})
					}
				case "attribute":
					obj := left.ChildByFieldName("object")
					if obj != nil && obj.Type() == "identifier" && obj.Content(src) == "self" {
						out = append(out, langspec.Binding{Name: langspec.FieldText(left, "attribute", src), Type: typ, Line: langspec.NodeLine(left)})
					}
				}
			}
		}
		langspec.ForEachNamedChild(node, func(c *sitter.Node) { visit(c, selfOnly) })
	}
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		switch c.Type() {
		case "expression_statement":
			visit(c, false)
		case "function_definition":
			if fb := c.ChildByFieldName("body"); fb != nil {
				visit(fb, true)
			}
		}
	})
	return out
}

// pyParams 从Python函数定义中提取参数列表
func pyParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		switch p.Type() {
		case "identifier":
			out = append(out, langspec.Binding{Name: p.Content(src), Line: langspec.NodeLine(p)})
		case "typed_parameter":
			var name string
			if id := langspec.FirstChildOfType(p, "identifier"); id != nil {
				name = id.Content(src)
			}
			if name == "" {
				return
			}
			out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(p, "type", src), Line: langspec.NodeLine(p)})
		case "default_parameter":
			if name := langspec.FieldText(p, "name", src); name != "" {
				out = append(out, langspec.Binding{Name: name, Line: langspec.NodeLine(p)})
			}
		case "typed_default_parameter":
			if name := langspec.FieldText(p, "name", src); name != "" {
				out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(p, "type", src), Line: langspec.NodeLine(p)})
			}
		}
	})
	return out
}

func pyLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	if n.Type() != "assignment" {
		return langspec.LocalBind{}, false
	}
	left := n.ChildByFieldName("left")
	if left == nil {
		return langspec.LocalBind{}, false
	}
	declType := langspec.FieldText(n, "type", src)
	init := n.ChildByFieldName("right")
	switch left.Type() {
	case "identifier":
		return langspec.LocalBind{Name: left.Content(src), DeclType: declType, Init: init}, true
	case "attribute":
		obj := left.ChildByFieldName("object")
		if obj != nil && obj.Type() == "identifier" && obj.Content(src) == "self" {
			return langspec.LocalBind{Name: langspec.FieldText(left, "attribute", src), DeclType: declType, Init: init, Field: true}, true
		}
	}
	return langspec.LocalBind{}, false
}

func pyCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call" {
		return nil, "", false
	}
	fn := n.ChildByFieldName("function")
	if fn == nil || fn.Type() != "attribute" {
		return nil, "", false
	}
	obj := fn.ChildByFieldName("object")
	if obj == nil {
		return nil, "", false
	}
	return obj, langspec.FieldText(fn, "attribute", src), true
}

func pyNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "call" {
		return ""
	}
	fn := n.ChildByFieldName("function")
	if fn == nil || fn.Type() != "identifier" {
		return ""
	}
	name := fn.Content(src)
	if name == "" {
		return ""
	}
	r := []rune(name)
	if !unicode.IsUpper(r[0]) {
		return ""
	}
	return name
}

// pyImports 解析Python导入语句，支持 from ... import 和 import ... 两种形式
func pyImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		switch n.Type() {
		case "import_from_statement":
			module := langspec.FieldText(n, "module_name", src)
			if module == "" {
				return
			}
			path := strings.ReplaceAll(module, ".", "/")
			langspec.ForEachNamedChild(n, func(c *sitter.Node) {
				switch c.Type() {
				case "dotted_name":
					if c.Content(src) == module {
						return
					}
					out = append(out, langspec.Import{Local: c.Content(src), Path: path})
				case "aliased_import":
					alias := langspec.FieldText(c, "alias", src)
					name := langspec.FieldText(c, "name", src)
					if alias == "" {
						alias = name
					}
					if alias != "" {
						out = append(out, langspec.Import{Local: alias, Path: path})
					}
				}
			})
		case "import_statement":
			// 裸 import 语句不提取具体符号
		default:
			langspec.ForEachNamedChild(n, visit)
		}
	}
	visit(root)
	return out
}
