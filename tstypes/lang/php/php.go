package php

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/php"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func PhpSpec() *langspec.LangSpec {
	grammar := php.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "php-types",
		Languages:    []string{"php"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_declaration":     true,
			"interface_declaration": true,
			"trait_declaration":     true,
			"enum_declaration":      true,
		},
		FuncDeclTypes: map[string]bool{
			"method_declaration": true,
		},
		SelfName:     "$this",
		TypeDeclName: langspec.NameField,
		Supertypes:   phpSupertypes,
		Fields:       phpFields,
		Params:       phpParams,
		ReturnType:   phpReturnType,
		LocalBinding: phpLocalBinding,
		Call:         phpCall,
		NewExprType:  phpNewExprType,
		FieldRef:     phpFieldRef,
		Imports:      phpImports,
	}
}

func phpFindChild(n *sitter.Node, typeName string) *sitter.Node {
	return langspec.FirstChildOfType(n, typeName)
}

// phpSupertypes 解析PHP类型声明的继承/实现关系，提取 extends 和 implements 列表
func phpSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	langspec.ForEachNamedChild(n, func(c *sitter.Node) {
		switch c.Type() {
		case "base_clause":
			langspec.ForEachNamedChild(c, func(ch *sitter.Node) {
				if ch.Type() == "name" || ch.Type() == "qualified_name" {
					out = append(out, langspec.SuperRef{
						Name: ch.Content(src), Kind: basetypes.EdgeExtends, Line: langspec.NodeLine(ch),
					})
				}
			})
		case "class_interface_clause":
			langspec.ForEachNamedChild(c, func(ch *sitter.Node) {
				if ch.Type() == "name" || ch.Type() == "qualified_name" {
					out = append(out, langspec.SuperRef{
						Name: ch.Content(src), Kind: basetypes.EdgeImplements, Line: langspec.NodeLine(ch),
					})
				}
			})
		}
	})
	return out
}

// phpFields 从PHP类体中提取属性声明列表
func phpFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := phpFindChild(n, "declaration_list")
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "property_declaration" {
			return
		}
		typ := phpPropertyType(c, src)
		langspec.ForEachNamedChild(c, func(d *sitter.Node) {
			if d.Type() != "property_element" {
				return
			}
			if name := phpExtractVarName(d, src); name != "" {
				out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(d)})
			}
		})
	})
	return out
}

func phpPropertyType(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		switch c.Type() {
		case "primitive_type", "named_type", "type":
			return c.Content(src)
		}
	}
	return ""
}

func phpExtractVarName(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "variable_name" {
			return phpStripDollar(c.Content(src))
		}
	}
	return ""
}

func phpStripDollar(s string) string {
	return strings.TrimPrefix(s, "$")
}

// phpParams 从PHP方法中提取参数列表
func phpParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := phpFindChild(fn, "formal_parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		if p.Type() != "simple_parameter" {
			return
		}
		name := ""
		typ := ""
		for j := 0; j < int(p.NamedChildCount()); j++ {
			c := p.NamedChild(j)
			switch c.Type() {
			case "variable_name":
				name = phpStripDollar(c.Content(src))
			case "primitive_type", "named_type", "type":
				typ = c.Content(src)
			}
		}
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(p)})
		}
	})
	return out
}

func phpReturnType(fn *sitter.Node, src []byte) string {
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		switch c.Type() {
		case "primitive_type", "named_type", "type":
			return c.Content(src)
		}
	}
	return ""
}

func phpLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "expression_statement":
		expr := n.NamedChild(0)
		if expr == nil || expr.Type() != "assignment_expression" {
			return langspec.LocalBind{}, false
		}
		left := expr.ChildByFieldName("left")
		if left == nil || left.Type() != "variable_name" {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{
			Name: phpStripDollar(left.Content(src)),
			Init: expr.ChildByFieldName("right"),
		}, true
	case "assignment_expression":
		left := n.ChildByFieldName("left")
		if left == nil || left.Type() != "variable_name" {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{
			Name: phpStripDollar(left.Content(src)),
			Init: n.ChildByFieldName("right"),
		}, true
	}
	return langspec.LocalBind{}, false
}

func phpCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "member_call_expression" {
		return nil, "", false
	}
	recv := n.ChildByFieldName("object")
	if recv == nil {
		for i := 0; i < int(n.NamedChildCount()); i++ {
			c := n.NamedChild(i)
			if c.Type() == "variable_name" {
				recv = c
				break
			}
		}
	}
	if recv == nil {
		return nil, "", false
	}
	method := langspec.FieldText(n, "name", src)
	if method == "" {
		return nil, "", false
	}
	return recv, method, true
}

func phpNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "object_creation_expression" {
		return ""
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		switch c.Type() {
		case "name", "qualified_name", "scope_resolution_expression":
			return c.Content(src)
		}
	}
	return ""
}

func phpFieldRef(n *sitter.Node, src []byte) (string, bool) {
	if n.Type() != "member_access_expression" {
		return "", false
	}
	recv := n.ChildByFieldName("object")
	if recv == nil {
		return "", false
	}
	recvText := recv.Content(src)
	if !strings.HasSuffix(recvText, "$this") {
		return "", false
	}
	prop := n.ChildByFieldName("name")
	if prop == nil {
		return "", false
	}
	return prop.Content(src), true
}

// phpImports 解析PHP use 导入语句，支持 group 语法和别名
func phpImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "namespace_use_declaration" {
			prefix := ""
			var clauses []*sitter.Node
			langspec.ForEachNamedChild(n, func(c *sitter.Node) {
				switch c.Type() {
				case "namespace_name":
					prefix = c.Content(src)
				case "namespace_use_clause":
					clauses = append(clauses, c)
				case "namespace_use_group":
					langspec.ForEachNamedChild(c, func(ch *sitter.Node) {
						if ch.Type() == "namespace_use_clause" {
							clauses = append(clauses, ch)
						}
					})
				}
			})
			for _, clause := range clauses {
				path := ""
				alias := ""
				langspec.ForEachNamedChild(clause, func(ch *sitter.Node) {
					switch ch.Type() {
					case "name", "qualified_name":
						path = ch.Content(src)
					case "namespace_aliasing_clause":
						alias = langspec.FieldText(ch, "name", src)
					}
				})
				if path == "" {
					return
				}
				fullPath := path
				if prefix != "" {
					fullPath = prefix + "\\" + path
				}
				local := alias
				if local == "" {
					parts := strings.Split(path, "\\")
					local = parts[len(parts)-1]
				}
				out = append(out, langspec.Import{
					Local: local,
					Path:  strings.ReplaceAll(fullPath, "\\", "/"),
				})
			}
			return
		}
		langspec.ForEachNamedChild(n, visit)
	}
	visit(root)
	return out
}
