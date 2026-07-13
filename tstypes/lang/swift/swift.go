package swift

import (
	"strings"

	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/swift"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func SwiftSpec() *langspec.LangSpec {
	grammar := swift.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "swift-types",
		Languages:    []string{"swift"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_declaration":    true,
			"protocol_declaration": true,
		},
		FuncDeclTypes: map[string]bool{
			"function_declaration": true,
		},
		SelfName:     "self",
		TypeDeclName: langspec.NameField,
		Supertypes:   swiftSupertypes,
		Fields:       swiftFields,
		Params:       swiftParams,
		ReturnType:   swiftReturnType,
		LocalBinding: swiftLocalBinding,
		Call:         swiftCall,
		NewExprType:  swiftNewExprType,
		FieldRef:     swiftFieldRef,
		Imports:      swiftImports,
	}
}

// swiftSupertypes 解析Swift类定义的父类型（inheritance_specifier）
func swiftSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	langspec.ForEachNamedChild(n, func(c *sitter.Node) {
		if c.Type() != "inheritance_specifier" {
			return
		}
		for j := 0; j < int(c.NamedChildCount()); j++ {
			t := c.NamedChild(j)
			if t.Type() == "user_type" {
				out = append(out, langspec.SuperRef{
					Name: t.Content(src),
					Kind: "",
					Line: langspec.NodeLine(t),
				})
				break
			}
		}
	})
	return out
}

// swiftFields 从Swift类体中提取属性声明
func swiftFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil || body.Type() != "class_body" {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "property_declaration" {
			return
		}
		name := ""
		typ := ""
		langspec.ForEachNamedChild(c, func(d *sitter.Node) {
			if d.Type() == "pattern" {
				name = extractSwiftIdentifier(d, src)
			}
			if d.Type() == "type_annotation" {
				langspec.ForEachNamedChild(d, func(t *sitter.Node) {
					if t.Type() == "user_type" {
						typ = t.Content(src)
					}
				})
			}
			// 从初始化表达式推导类型
			if d.Type() == "call_expression" && typ == "" {
				langspec.ForEachNamedChild(d, func(id *sitter.Node) {
					if id.Type() == "simple_identifier" {
						typ = id.Content(src)
					}
				})
			}
		})
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(c)})
		}
	})
	return out
}

func extractSwiftIdentifier(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if n.NamedChild(i).Type() == "simple_identifier" {
			return n.NamedChild(i).Content(src)
		}
	}
	return ""
}

// swiftParams 从Swift函数声明中提取参数
func swiftParams(fn *sitter.Node, src []byte) []langspec.Binding {
	var out []langspec.Binding
	langspec.ForEachNamedChild(fn, func(p *sitter.Node) {
		if p.Type() != "parameter" {
			return
		}
		name := ""
		typ := ""
		langspec.ForEachNamedChild(p, func(c *sitter.Node) {
			if c.Type() == "simple_identifier" {
				name = c.Content(src)
			} else if c.Type() == "user_type" {
				typ = c.Content(src)
			}
		})
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(p)})
		}
	})
	return out
}

// swiftReturnType 从Swift函数声明中提取返回类型
func swiftReturnType(fn *sitter.Node, src []byte) string {
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() == "user_type" || c.Type() == "type_identifier" {
			return c.Content(src)
		}
	}
	return ""
}

// swiftLocalBinding 从Swift局部常量/变量声明中提取绑定
func swiftLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	if n.Type() != "property_declaration" {
		return langspec.LocalBind{}, false
	}
	name := ""
	declType := ""
	var init *sitter.Node
	langspec.ForEachNamedChild(n, func(d *sitter.Node) {
		if d.Type() == "pattern" {
			name = extractSwiftIdentifier(d, src)
		}
		if d.Type() == "type_annotation" {
			langspec.ForEachNamedChild(d, func(t *sitter.Node) {
				if t.Type() == "user_type" {
					declType = t.Content(src)
				}
			})
		}
		if d.Type() == "call_expression" {
			init = d
		}
	})
	if name == "" {
		return langspec.LocalBind{}, false
	}
	return langspec.LocalBind{Name: name, DeclType: declType, Init: init}, true
}

// swiftCall 从Swift调用表达式中提取接收者和方法名
func swiftCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call_expression" {
		return nil, "", false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() != "navigation_expression" {
			continue
		}
		recv := c.NamedChild(0)
		if recv == nil {
			return nil, "", false
		}
		for j := 0; j < int(c.NamedChildCount()); j++ {
			suffix := c.NamedChild(j)
			if suffix.Type() == "navigation_suffix" {
				for k := 0; k < int(suffix.NamedChildCount()); k++ {
					if suffix.NamedChild(k).Type() == "simple_identifier" {
						return recv, suffix.NamedChild(k).Content(src), true
					}
				}
			}
		}
	}
	return nil, "", false
}

// swiftNewExprType 从Swift构造表达式（`Svc()`）中提取类型名
func swiftNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "call_expression" {
		return ""
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "simple_identifier" {
			name := c.Content(src)
			if name != "self" && name != "super" {
				return name
			}
		}
	}
	return ""
}

// swiftFieldRef 从Swift属性访问（self.property）中提取字段名
func swiftFieldRef(n *sitter.Node, src []byte) (string, bool) {
	if n.Type() != "navigation_expression" {
		return "", false
	}
	recv := n.NamedChild(0)
	if recv == nil || recv.Type() != "simple_identifier" || recv.Content(src) != "self" {
		return "", false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "navigation_suffix" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				if c.NamedChild(j).Type() == "simple_identifier" {
					return c.NamedChild(j).Content(src), true
				}
			}
		}
	}
	return "", false
}

// swiftImports 解析Swift import 语句
func swiftImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "import_declaration" {
			return
		}
		for j := 0; j < int(c.NamedChildCount()); j++ {
			d := c.NamedChild(j)
			if d.Type() == "identifier" {
				full := d.Content(src)
				path := strings.ReplaceAll(full, ".", "/")
				local := full
				if idx := strings.LastIndex(full, "."); idx >= 0 {
					local = full[idx+1:]
				}
				out = append(out, langspec.Import{Local: local, Path: path})
				break
			}
		}
	})
	return out
}
