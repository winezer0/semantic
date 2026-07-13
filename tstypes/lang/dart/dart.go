package dart

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/dart"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func DartSpec() *langspec.LangSpec {
	grammar := dart.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "dart-types",
		Languages:    []string{"dart"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_definition":      true,
			"mixin_declaration":     true,
			"extension_declaration": true,
		},
		FuncDeclTypes: map[string]bool{
			"method_signature": true,
		},
		SelfName:     "this",
		TypeDeclName: langspec.NameField,
		Supertypes:   dartSupertypes,
		Fields:       dartFields,
		Params:       dartParams,
		ReturnType:   dartReturnType,
		LocalBinding: dartLocalBinding,
		Call:         dartCall,
		NewExprType:  dartNewExprType,
		FieldRef:     dartFieldRef,
		Imports:      dartImports,
	}
}

func dartSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	addTypes := func(c *sitter.Node, kind basetypes.EdgeKind) {
		langspec.ForEachNamedChild(c, func(t *sitter.Node) {
			if t.Type() == "type_identifier" || t.Type() == "identifier" {
				out = append(out, langspec.SuperRef{Name: t.Content(src), Kind: kind, Line: langspec.NodeLine(t)})
			}
		})
	}
	if sup := n.ChildByFieldName("superclass"); sup != nil {
		addTypes(sup, basetypes.EdgeExtends)
	}
	if ifaces := n.ChildByFieldName("interfaces"); ifaces != nil {
		addTypes(ifaces, basetypes.EdgeImplements)
	}
	langspec.ForEachNamedChild(n, func(c *sitter.Node) {
		if c.Type() == "with_clause" {
			addTypes(c, basetypes.EdgeImplements)
		}
	})
	return out
}

func dartFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil {
		for i := 0; i < int(n.NamedChildCount()); i++ {
			if n.NamedChild(i).Type() == "class_body" || n.NamedChild(i).Type() == "extension_body" {
				body = n.NamedChild(i)
				break
			}
		}
	}
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "declaration" {
			return
		}
		typ := ""
		name := ""
		langspec.ForEachNamedChild(c, func(d *sitter.Node) {
			if d.Type() == "type_identifier" || d.Type() == "void_type" || d.Type() == "builtin_type" {
				typ = d.Content(src)
			}
			if d.Type() == "initialized_identifier_list" || d.Type() == "initialized_identifier" {
				name = dartExtractFirstName(d, src)
				if typ == "" {
					typ = dartExtractInitType(d, src)
				}
			}
		})
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(c)})
		}
	})
	return out
}

func dartExtractFirstName(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "identifier" {
			return c.Content(src)
		}
		if c.Type() == "initialized_identifier" {
			return dartExtractFirstName(c, src)
		}
	}
	return ""
}

func dartExtractInitType(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "identifier" && i+1 < int(n.NamedChildCount()) {
			next := n.NamedChild(i + 1)
			if next.Type() == "selector" && next.NamedChildCount() > 0 {
				if sel := next.NamedChild(0); sel.Type() == "unconditional_assignable_selector" {
					return c.Content(src)
				}
			}
		}
	}
	return ""
}

func dartParams(fn *sitter.Node, src []byte) []langspec.Binding {
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() != "function_signature" {
			continue
		}
		for j := 0; j < int(c.NamedChildCount()); j++ {
			params := c.NamedChild(j)
			if params.Type() != "formal_parameter_list" {
				continue
			}
			var out []langspec.Binding
			langspec.ForEachNamedChild(params, func(p *sitter.Node) {
				if p.Type() != "formal_parameter" {
					return
				}
				name := ""
				typ := ""
				langspec.ForEachNamedChild(p, func(child *sitter.Node) {
					if child.Type() == "identifier" {
						name = child.Content(src)
					} else if child.Type() == "type_identifier" || child.Type() == "builtin_type" {
						typ = child.Content(src)
					}
				})
				if name != "" {
					out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(p)})
				}
			})
			return out
		}
	}
	return nil
}

func dartReturnType(fn *sitter.Node, src []byte) string {
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() == "function_signature" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				t := c.NamedChild(j)
				if t.Type() == "type_identifier" || t.Type() == "builtin_type" || t.Type() == "void_type" {
					return t.Content(src)
				}
			}
		}
	}
	return ""
}

func dartLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	if n.Type() != "local_variable_declaration" {
		return langspec.LocalBind{}, false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "initialized_variable_definition" {
			name := ""
			declType := ""
			langspec.ForEachNamedChild(c, func(d *sitter.Node) {
				if d.Type() == "identifier" {
					name = d.Content(src)
				} else if d.Type() == "type_identifier" || d.Type() == "builtin_type" {
					declType = d.Content(src)
				}
			})
			// 查找构造调用作为 init
			var init *sitter.Node
			for j := 0; j < int(c.NamedChildCount()); j++ {
				d := c.NamedChild(j)
				if d.Type() == "identifier" && j+1 < int(c.NamedChildCount()) {
					if next := c.NamedChild(j + 1); next.Type() == "selector" {
						init = c
						break
					}
				}
			}
			if name != "" {
				return langspec.LocalBind{Name: name, DeclType: declType, Init: init}, true
			}
		}
	}
	return langspec.LocalBind{}, false
}

func dartCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "expression_statement" {
		return nil, "", false
	}
	var recv *sitter.Node
	method := ""
	langspec.ForEachNamedChild(n, func(c *sitter.Node) {
		if c.Type() == "identifier" {
			recv = c
		}
		if c.Type() == "selector" {
			langspec.ForEachNamedChild(c, func(sel *sitter.Node) {
				if sel.Type() == "unconditional_assignable_selector" {
					langspec.ForEachNamedChild(sel, func(id *sitter.Node) {
						if id.Type() == "identifier" {
							method = id.Content(src)
						}
					})
				}
			})
		}
	})
	if recv != nil && method != "" {
		return recv, method, true
	}
	return nil, "", false
}

func dartNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "expression_statement" && n.Type() != "initialized_variable_definition" {
		return ""
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "identifier" && i+1 < int(n.NamedChildCount()) {
			next := n.NamedChild(i + 1)
			if next.Type() == "selector" {
				name := c.Content(src)
				if name != "this" && name != "super" {
					return name
				}
			}
		}
	}
	return ""
}

func dartFieldRef(n *sitter.Node, src []byte) (string, bool) {
	if n.Type() != "expression_statement" {
		return "", false
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "identifier" && c.Content(src) == "this" && i+1 < int(n.NamedChildCount()) {
			sel := n.NamedChild(i + 1)
			if sel.Type() == "selector" {
				for j := 0; j < int(sel.NamedChildCount()); j++ {
					us := sel.NamedChild(j)
					if us.Type() == "unconditional_assignable_selector" {
						for k := 0; k < int(us.NamedChildCount()); k++ {
							if us.NamedChild(k).Type() == "identifier" {
								return us.NamedChild(k).Content(src), true
							}
						}
					}
				}
			}
		}
	}
	return "", false
}

func dartImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "import_or_export" {
			return
		}
		langspec.ForEachNamedChild(c, func(imp *sitter.Node) {
			if imp.Type() != "library_import" && imp.Type() != "library_export" {
				return
			}
			langspec.ForEachNamedChild(imp, func(spec *sitter.Node) {
				if spec.Type() != "import_specification" && spec.Type() != "export_specification" {
					return
				}
				uri := extractDartURI(spec, src)
				if uri == "" {
					return
				}
				path := strings.Trim(uri, "'\"")
				local := path
				if idx := strings.LastIndex(path, "/"); idx >= 0 {
					local = path[idx+1:]
				}
				if idx := strings.LastIndex(local, "."); idx >= 0 {
					local = local[:idx]
				}
				if local != "" {
					out = append(out, langspec.Import{Local: local, Path: path})
				}
			})
		})
	})
	return out
}

func extractDartURI(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "configurable_uri" {
			return extractDartURI(c, src)
		}
		if c.Type() == "uri" {
			return extractDartURI(c, src)
		}
		if c.Type() == "string_literal" {
			for j := 0; j < int(c.NamedChildCount()); j++ {
				return c.NamedChild(j).Content(src)
			}
		}
	}
	return ""
}
