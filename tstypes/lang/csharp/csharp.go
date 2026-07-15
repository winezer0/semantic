package csharp

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/csharp"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func CSharpSpec() *langspec.LangSpec {
	grammar := csharp.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "csharp-types",
		Languages:    []string{"csharp"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_declaration":     true,
			"interface_declaration": true,
			"struct_declaration":    true,
			"record_declaration":    true,
			"enum_declaration":      true,
		},
		FuncDeclTypes: map[string]bool{
			"method_declaration":       true,
			"constructor_declaration":  true,
			"local_function_statement": true,
		},
		SelfName:     "this",
		TypeDeclName: langspec.NameField,
		Supertypes:   csharpSupertypes,
		Fields:       csharpFields,
		Params:       csharpParams,
		ReturnType: func(fn *sitter.Node, src []byte) string {
			switch fn.Type() {
			case "method_declaration", "local_function_statement":
				if t := langspec.FieldText(fn, "returns", src); t != "" {
					return t
				}
				return langspec.FieldText(fn, "type", src)
			}
			return ""
		},
		LocalBinding: csharpLocalBinding,
		Call:         csharpCall,
		NewExprType: func(n *sitter.Node, src []byte) string {
			if n.Type() != "object_creation_expression" {
				return ""
			}
			return langspec.FieldText(n, "type", src)
		},
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "member_access_expression" {
				return "", false
			}
			obj := n.ChildByFieldName("expression")
			if obj == nil || (obj.Type() != "this" && obj.Type() != "this_expression") {
				return "", false
			}
			return langspec.FieldText(n, "name", src), true
		},
		Imports: csharpImports,
	}
}

// csharpSupertypes 解析C#类型声明的基类/接口列表，提取继承/实现关系
func csharpSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	baseList := n.ChildByFieldName("bases")
	if baseList == nil {
		baseList = langspec.ChildByType(n, "base_list")
	}
	if baseList == nil {
		return nil
	}
	kind := basetypes.EdgeKind("")
	if n.Type() == "interface_declaration" {
		kind = basetypes.EdgeExtends
	}
	var out []langspec.SuperRef
	langspec.ForEachNamedChild(baseList, func(entry *sitter.Node) {
		name := entry.Content(src)
		if entry.Type() == "primary_constructor_base_type" {
			if t := langspec.FirstChildOfType(entry, "identifier"); t != nil {
				name = t.Content(src)
			}
		}
		if name == "" {
			return
		}
		out = append(out, langspec.SuperRef{Name: name, Kind: kind, Line: langspec.NodeLine(entry)})
	})
	return out
}

// csharpFields 从C#类/结构体体中提取字段和属性声明列表
func csharpFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		switch c.Type() {
		case "field_declaration":
			decl := langspec.FirstChildOfType(c, "variable_declaration")
			if decl == nil {
				return
			}
			typ := langspec.FieldText(decl, "type", src)
			langspec.ForEachNamedChild(decl, func(d *sitter.Node) {
				if d.Type() != "variable_declarator" {
					return
				}
				if name := csharpDeclaratorName(d, src); name != "" {
					out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(d)})
				}
			})
		case "property_declaration":
			if name := langspec.FieldText(c, "name", src); name != "" {
				out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(c, "type", src), Line: langspec.NodeLine(c)})
			}
		}
	})
	return out
}

// csharpParams 从C#方法/构造函数中提取参数列表
func csharpParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		if p.Type() != "parameter" {
			return
		}
		if name := langspec.FieldText(p, "name", src); name != "" {
			out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(p, "type", src), Line: langspec.NodeLine(p)})
		}
	})
	return out
}

func csharpLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "local_declaration_statement":
		decl := langspec.FirstChildOfType(n, "variable_declaration")
		if decl == nil {
			return langspec.LocalBind{}, false
		}
		d := langspec.FirstChildOfType(decl, "variable_declarator")
		if d == nil {
			return langspec.LocalBind{}, false
		}
		var init *sitter.Node
		if eq := langspec.FirstChildOfType(d, "equals_value_clause"); eq != nil {
			init = eq.NamedChild(int(eq.NamedChildCount()) - 1)
		} else if count := int(d.NamedChildCount()); count > 1 {
			init = d.NamedChild(count - 1)
		}
		return langspec.LocalBind{
			Name:     csharpDeclaratorName(d, src),
			DeclType: langspec.FieldText(decl, "type", src),
			Init:     init,
		}, true
	case "assignment_expression":
		left := n.ChildByFieldName("left")
		if left == nil || left.Type() != "identifier" {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{Name: left.Content(src), Init: n.ChildByFieldName("right")}, true
	}
	return langspec.LocalBind{}, false
}

func csharpDeclaratorName(d *sitter.Node, src []byte) string {
	if name := langspec.FieldText(d, "name", src); name != "" {
		return name
	}
	if id := langspec.FirstChildOfType(d, "identifier"); id != nil {
		return id.Content(src)
	}
	return ""
}

func csharpCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "invocation_expression" {
		return nil, "", false
	}
	fn := n.ChildByFieldName("function")
	if fn == nil || fn.Type() != "member_access_expression" {
		return nil, "", false
	}
	obj := fn.ChildByFieldName("expression")
	if obj == nil {
		return nil, "", false
	}
	return obj, langspec.FieldText(fn, "name", src), true
}

// csharpImports 解析C# using 导入语句，提取命名空间别名与路径映射。
// 忽略 `using static` 导入（静态成员导入，非类型导入）。
// 普通 `using Ns;` 取命名空间末段为 local；`using Alias = Ns;` 取显式别名为 local。
func csharpImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "using_directive" {
			return
		}
		// 跳过 `using static`：静态导入导入的是成员而非类型，
		// 不能用于类型名称消歧。
		for j := 0; j < int(c.ChildCount()); j++ {
			if ch := c.Child(j); ch != nil && ch.Type() == "static" {
				return
			}
		}
		// 提取命名空间全路径
		var qualified string
		for j := 0; j < int(c.NamedChildCount()); j++ {
			if c.NamedChild(j).Type() == "qualified_name" {
				qualified = c.NamedChild(j).Content(src)
				break
			}
		}
		if qualified == "" {
			return
		}
		path := strings.ReplaceAll(qualified, ".", "/")
		// 确定 local 名称：显式别名优先，否则取路径末段
		local := ""
		if aliasNode := c.ChildByFieldName("name"); aliasNode != nil {
			local = aliasNode.Content(src)
		} else if idx := strings.LastIndex(qualified, "."); idx >= 0 {
			local = qualified[idx+1:]
		} else {
			local = qualified
		}
		out = append(out, langspec.Import{Local: local, Path: path})
	})
	return out
}
