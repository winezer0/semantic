package rust

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/rust"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func RustSpec() *langspec.LangSpec {
	grammar := rust.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "rust-types",
		Languages:    []string{"rust"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"struct_item": true,
			"enum_item":   true,
			"trait_item":  true,
			"union_item":  true,
			"impl_item":   true,
			"type_item":   true,
		},
		FuncDeclTypes: map[string]bool{
			"function_item": true,
		},
		SelfName:     "self",
		TypeDeclName: rustTypeDeclName,
		Supertypes:   rustSupertypes,
		Fields:       rustFields,
		Params:       rustParams,
		ReturnType: func(fn *sitter.Node, src []byte) string {
			return langspec.FieldText(fn, "return_type", src)
		},
		LocalBinding: rustLocalBinding,
		Call:         rustCall,
		NewExprType:  rustNewExprType,
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "field_expression" {
				return "", false
			}
			val := n.ChildByFieldName("value")
			if val == nil || val.Type() != "self" {
				return "", false
			}
			return langspec.FieldText(n, "field", src), true
		},
		Imports: rustImports,
	}
}

func rustTypeDeclName(n *sitter.Node, src []byte) string {
	if n.Type() == "impl_item" {
		t := n.ChildByFieldName("type")
		if t == nil {
			return ""
		}
		return langspec.NormalizeTypeName(t.Content(src))
	}
	return langspec.FieldText(n, "name", src)
}

func rustSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	if n.Type() != "impl_item" {
		return nil
	}
	tr := n.ChildByFieldName("trait")
	if tr == nil {
		return nil
	}
	return []langspec.SuperRef{{Name: tr.Content(src), Kind: basetypes.EdgeImplements, Line: langspec.NodeLine(tr)}}
}

// rustFields 从Rust结构体/联合体中提取字段声明列表
func rustFields(n *sitter.Node, src []byte) []langspec.Binding {
	if n.Type() != "struct_item" && n.Type() != "union_item" {
		return nil
	}
	body := n.ChildByFieldName("body")
	if body == nil || body.Type() != "field_declaration_list" {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "field_declaration" {
			return
		}
		if name := langspec.FieldText(c, "name", src); name != "" {
			out = append(out, langspec.Binding{Name: name, Type: langspec.FieldText(c, "type", src), Line: langspec.NodeLine(c)})
		}
	})
	return out
}

// rustParams 从Rust函数中提取参数列表
func rustParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		if p.Type() != "parameter" {
			return
		}
		pattern := p.ChildByFieldName("pattern")
		if pattern == nil || pattern.Type() != "identifier" {
			return
		}
		out = append(out, langspec.Binding{Name: pattern.Content(src), Type: langspec.FieldText(p, "type", src), Line: langspec.NodeLine(p)})
	})
	return out
}

func rustLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "let_declaration":
		pattern := n.ChildByFieldName("pattern")
		if pattern == nil || pattern.Type() != "identifier" {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{
			Name:     pattern.Content(src),
			DeclType: langspec.FieldText(n, "type", src),
			Init:     n.ChildByFieldName("value"),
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

func rustCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call_expression" {
		return nil, "", false
	}
	fn := n.ChildByFieldName("function")
	if fn == nil || fn.Type() != "field_expression" {
		return nil, "", false
	}
	val := fn.ChildByFieldName("value")
	field := fn.ChildByFieldName("field")
	if val == nil || field == nil || field.Type() != "field_identifier" {
		return nil, "", false
	}
	return val, field.Content(src), true
}

func rustNewExprType(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "struct_expression":
		if name := n.ChildByFieldName("name"); name != nil {
			return langspec.NormalizeTypeName(name.Content(src))
		}
	case "call_expression":
		fn := n.ChildByFieldName("function")
		if fn == nil {
			return ""
		}
		if fn.Type() == "scoped_identifier" || fn.Type() == "generic_function" {
			text := fn.Content(src)
			segs := strings.Split(text, "::")
			if len(segs) < 2 || strings.TrimSpace(segs[len(segs)-1]) != "new" {
				return ""
			}
			owner := strings.TrimSpace(segs[len(segs)-2])
			if owner == "" || owner == "Self" {
				return ""
			}
			return langspec.NormalizeTypeName(owner)
		}
	}
	return ""
}

// rustImports 解析Rust use语句，提取导入别名与路径映射
func rustImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "use_declaration" {
			if arg := n.ChildByFieldName("argument"); arg != nil {
				out = append(out, rustUseImports(arg, src, "")...)
			}
			return
		}
		langspec.ForEachNamedChild(n, visit)
	}
	visit(root)
	return out
}

// rustUseImports 递归解析Rust use语句的路径和别名，支持嵌套作用域和多级别引入
func rustUseImports(n *sitter.Node, src []byte, prefix string) []langspec.Import {
	switch n.Type() {
	case "identifier", "type_identifier":
		return []langspec.Import{{Local: n.Content(src), Path: prefix}}
	case "scoped_identifier":
		full := strings.ReplaceAll(n.Content(src), "::", "/")
		name := full
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		return []langspec.Import{{Local: name, Path: joinUsePath(prefix, useParent(full))}}
	case "use_as_clause":
		alias := langspec.FieldText(n, "alias", src)
		path := n.ChildByFieldName("path")
		if alias == "" || path == nil {
			return nil
		}
		full := strings.ReplaceAll(path.Content(src), "::", "/")
		return []langspec.Import{{Local: alias, Path: joinUsePath(prefix, useParent(full))}}
	case "scoped_use_list":
		path := n.ChildByFieldName("path")
		list := n.ChildByFieldName("list")
		if list == nil {
			return nil
		}
		base := prefix
		if path != nil {
			base = joinUsePath(prefix, strings.ReplaceAll(path.Content(src), "::", "/"))
		}
		var out []langspec.Import
		langspec.ForEachNamedChild(list, func(c *sitter.Node) {
			out = append(out, rustUseImports(c, src, base)...)
		})
		return out
	case "use_list":
		var out []langspec.Import
		langspec.ForEachNamedChild(n, func(c *sitter.Node) {
			out = append(out, rustUseImports(c, src, prefix)...)
		})
		return out
	}
	return nil
}

func joinUsePath(prefix, rest string) string {
	for _, tok := range []string{"crate", "self", "super"} {
		rest = strings.TrimPrefix(rest, tok+"/")
		if rest == tok {
			rest = ""
		}
	}
	switch {
	case prefix == "":
		return rest
	case rest == "":
		return prefix
	}
	return prefix + "/" + rest
}

func useParent(full string) string {
	if i := strings.LastIndex(full, "/"); i >= 0 {
		return full[:i]
	}
	return ""
}
