package java

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/java"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func JavaSpec() *langspec.LangSpec {
	grammar := java.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "java-types",
		Languages:    []string{"java"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_declaration":     true,
			"interface_declaration": true,
			"enum_declaration":      true,
		},
		FuncDeclTypes: map[string]bool{
			"method_declaration":      true,
			"constructor_declaration": true,
		},
		SelfName:     "this",
		TypeDeclName: langspec.NameField,
		Supertypes:   javaSupertypes,
		Fields:       javaFields,
		Params:       javaParams,
		ReturnType: func(fn *sitter.Node, src []byte) string {
			if fn.Type() != "method_declaration" {
				return ""
			}
			return langspec.FieldText(fn, "type", src)
		},
		LocalBinding: javaLocalBinding,
		Call:         javaCall,
		NewExprType: func(n *sitter.Node, src []byte) string {
			if n.Type() != "object_creation_expression" {
				return ""
			}
			return langspec.FieldText(n, "type", src)
		},
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "field_access" {
				return "", false
			}
			obj := n.ChildByFieldName("object")
			if obj == nil || obj.Type() != "this" {
				return "", false
			}
			return langspec.FieldText(n, "field", src), true
		},
		Imports: javaImports,
	}
}

// javaSupertypes 解析Java类型声明的父类/父接口，提取继承/实现关系列表
func javaSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	switch n.Type() {
	case "class_declaration":
		if sup := n.ChildByFieldName("superclass"); sup != nil {
			langspec.ForEachNamedChild(sup, func(c *sitter.Node) {
				switch c.Type() {
				case "type_identifier", "generic_type", "scoped_type_identifier":
					out = append(out, langspec.SuperRef{Name: c.Content(src), Kind: basetypes.EdgeExtends, Line: langspec.NodeLine(c)})
				}
			})
		}
		if ifaces := n.ChildByFieldName("interfaces"); ifaces != nil {
			out = append(out, javaTypeList(ifaces, src, basetypes.EdgeImplements)...)
		}
	case "interface_declaration":
		if c := langspec.ChildByType(n, "extends_interfaces"); c != nil {
			out = append(out, javaTypeList(c, src, basetypes.EdgeExtends)...)
		}
	case "enum_declaration":
		if ifaces := n.ChildByFieldName("interfaces"); ifaces != nil {
			out = append(out, javaTypeList(ifaces, src, basetypes.EdgeImplements)...)
		}
	}
	return out
}

// javaTypeList 递归遍历 type_list 节点，提取所有类型引用
func javaTypeList(n *sitter.Node, src []byte, kind basetypes.EdgeKind) []langspec.SuperRef {
	var out []langspec.SuperRef
	var visit func(c *sitter.Node)
	visit = func(c *sitter.Node) {
		if c == nil {
			return
		}
		switch c.Type() {
		case "type_list":
			langspec.ForEachNamedChild(c, visit)
		case "type_identifier", "generic_type", "scoped_type_identifier":
			out = append(out, langspec.SuperRef{Name: c.Content(src), Kind: kind, Line: langspec.NodeLine(c)})
		}
	}
	langspec.ForEachNamedChild(n, visit)
	return out
}

// javaFields 从Java类/接口体中提取字段声明列表
func javaFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "field_declaration" {
			return
		}
		typ := langspec.FieldText(c, "type", src)
		langspec.ForEachNamedChild(c, func(d *sitter.Node) {
			if d.Type() != "variable_declarator" {
				return
			}
			if name := langspec.FieldText(d, "name", src); name != "" {
				out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(d)})
			}
		})
	})
	return out
}

// javaParams 从Java方法/构造函数中提取参数列表
func javaParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		switch p.Type() {
		case "formal_parameter", "spread_parameter":
			name := langspec.FieldText(p, "name", src)
			if name == "" {
				for j := int(p.NamedChildCount()) - 1; j >= 0; j-- {
					if c := p.NamedChild(j); c.Type() == "variable_declarator" {
						name = langspec.FieldText(c, "name", src)
						break
					} else if c.Type() == "identifier" {
						name = c.Content(src)
						break
					}
				}
			}
			if name != "" {
				out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(p, "type", src), Line: langspec.NodeLine(p)})
			}
		}
	})
	return out
}

func javaLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "local_variable_declaration":
		decl := langspec.FirstChildOfType(n, "variable_declarator")
		if decl == nil {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{
			Name:     langspec.FieldText(decl, "name", src),
			DeclType: langspec.FieldText(n, "type", src),
			Init:     decl.ChildByFieldName("value"),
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

func javaCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "method_invocation" {
		return nil, "", false
	}
	obj := n.ChildByFieldName("object")
	if obj == nil {
		return nil, "", false
	}
	return obj, langspec.FieldText(n, "name", src), true
}

// javaImports 解析Java导入语句，提取导入别名与路径映射
func javaImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "import_declaration" {
			return
		}
		path := ""
		isWildcard := false
		for j := 0; j < int(c.ChildCount()); j++ {
			ch := c.Child(j)
			if ch == nil {
				continue
			}
			switch ch.Type() {
			case "scoped_identifier", "identifier":
				path = ch.Content(src)
			case "asterisk":
				isWildcard = true
			}
		}
		if path == "" || isWildcard {
			return
		}
		local := path
		if idx := strings.LastIndex(local, "."); idx >= 0 {
			local = local[idx+1:]
		}
		out = append(out, langspec.Import{Local: local, Path: strings.ReplaceAll(path, ".", "/")})
	})
	return out
}
