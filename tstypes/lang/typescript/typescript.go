package typescript

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/javascript"
	"github.com/winezer0/parser/tsitter/tsx"
	"github.com/winezer0/parser/tsitter/typescript"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func TypeScriptSpec() *langspec.LangSpec {
	tsGrammar := typescript.GetLanguage()
	tsxGrammar := tsx.GetLanguage()
	jsGrammar := javascript.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "typescript-types",
		Languages:    []string{"typescript", "javascript"},
		GrammarFor: func(filePath string) *sitter.Language {
			lower := strings.ToLower(filePath)
			switch {
			case strings.HasSuffix(lower, ".tsx"):
				return tsxGrammar
			case strings.HasSuffix(lower, ".js"), strings.HasSuffix(lower, ".jsx"),
				strings.HasSuffix(lower, ".mjs"), strings.HasSuffix(lower, ".cjs"):
				return jsGrammar
			default:
				return tsGrammar
			}
		},
		TypeDeclTypes: map[string]bool{
			"class_declaration":          true,
			"abstract_class_declaration": true,
			"interface_declaration":      true,
			"type_alias_declaration":     true,
			"enum_declaration":           true,
		},
		FuncDeclTypes: map[string]bool{
			"function_declaration":           true,
			"generator_function_declaration": true,
			"method_definition":              true,
			"arrow_function":                 true,
			"function_expression":            true,
		},
		SelfName:     "this",
		TypeDeclName: langspec.NameField,
		Supertypes:   tsSupertypes,
		Fields:       tsFields,
		Params:       tsParams,
		ReturnType: func(fn *sitter.Node, src []byte) string {
			return typeAnnotationText(fn.ChildByFieldName("return_type"), src)
		},
		LocalBinding: tsLocalBinding,
		Call:         tsCall,
		NewExprType: func(n *sitter.Node, src []byte) string {
			if n.Type() != "new_expression" {
				return ""
			}
			ctor := n.ChildByFieldName("constructor")
			if ctor == nil || ctor.Type() != "identifier" {
				return ""
			}
			return ctor.Content(src)
		},
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "member_expression" {
				return "", false
			}
			obj := n.ChildByFieldName("object")
			if obj == nil || obj.Type() != "this" {
				return "", false
			}
			return langspec.FieldText(n, "property", src), true
		},
		Imports: tsImports,
	}
}

// tsSupertypes 解析TypeScript类的 extends/implements 和接口的 extends 子句
func tsSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	collect := func(c *sitter.Node, kind basetypes.EdgeKind) {
		langspec.ForEachNamedChild(c, func(t *sitter.Node) {
			switch t.Type() {
			case "identifier", "type_identifier", "generic_type", "nested_type_identifier", "member_expression":
				out = append(out, langspec.SuperRef{Name: t.Content(src), Kind: kind, Line: langspec.NodeLine(t)})
			}
		})
	}
	switch n.Type() {
	case "class_declaration", "abstract_class_declaration":
		for i := 0; i < int(n.ChildCount()); i++ {
			h := n.Child(i)
			if h == nil || h.Type() != "class_heritage" {
				continue
			}
			sawClause := false
			langspec.ForEachNamedChild(h, func(c *sitter.Node) {
				switch c.Type() {
				case "extends_clause":
					sawClause = true
					collect(c, basetypes.EdgeExtends)
				case "implements_clause":
					sawClause = true
					collect(c, basetypes.EdgeImplements)
				}
			})
			if !sawClause {
				collect(h, basetypes.EdgeExtends)
			}
		}
	case "interface_declaration":
		for i := 0; i < int(n.ChildCount()); i++ {
			c := n.Child(i)
			if c != nil && (c.Type() == "extends_type_clause" || c.Type() == "extends_clause") {
				collect(c, basetypes.EdgeExtends)
			}
		}
	}
	return out
}

// tsFields 从TypeScript类体中提取字段声明，支持类型注解和 new 表达式推导
func tsFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := n.ChildByFieldName("body")
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "public_field_definition" && c.Type() != "field_definition" {
			return
		}
		name := langspec.FieldText(c, "name", src)
		if name == "" {
			return
		}
		typ := typeAnnotationText(c.ChildByFieldName("type"), src)
		if typ == "" {
			if v := c.ChildByFieldName("value"); v != nil && v.Type() == "new_expression" {
				if ctor := v.ChildByFieldName("constructor"); ctor != nil && ctor.Type() == "identifier" {
					typ = ctor.Content(src)
				}
			}
		}
		out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(c)})
	})
	return out
}

// tsParams 从TypeScript函数/方法中提取参数列表
func tsParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		switch p.Type() {
		case "required_parameter", "optional_parameter":
			pattern := p.ChildByFieldName("pattern")
			if pattern == nil || pattern.Type() != "identifier" {
				return
			}
			out = append(out, langspec.Binding{
				Name: pattern.Content(src),
				Type: typeAnnotationText(p.ChildByFieldName("type"), src),
				Line: langspec.NodeLine(p),
			})
		case "identifier":
			out = append(out, langspec.Binding{Name: p.Content(src), Line: langspec.NodeLine(p)})
		}
	})
	return out
}

func tsLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "variable_declarator":
		name := n.ChildByFieldName("name")
		if name == nil || name.Type() != "identifier" {
			return langspec.LocalBind{}, false
		}
		init := n.ChildByFieldName("value")
		if init != nil && (init.Type() == "arrow_function" || init.Type() == "function_expression") {
			return langspec.LocalBind{}, false
		}
		return langspec.LocalBind{
			Name:     name.Content(src),
			DeclType: typeAnnotationText(n.ChildByFieldName("type"), src),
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

func tsCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call_expression" {
		return nil, "", false
	}
	fn := n.ChildByFieldName("function")
	if fn == nil || fn.Type() != "member_expression" {
		return nil, "", false
	}
	obj := fn.ChildByFieldName("object")
	if obj == nil {
		return nil, "", false
	}
	prop := fn.ChildByFieldName("property")
	if prop == nil || prop.Type() != "property_identifier" {
		return nil, "", false
	}
	return obj, prop.Content(src), true
}

// tsImports 解析TypeScript import 语句，支持默认导入和具名导入（含别名）
func tsImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(stmt *sitter.Node) {
		if stmt.Type() != "import_statement" {
			return
		}
		source := langspec.FieldText(stmt, "source", src)
		source = strings.Trim(source, "\"'`")
		if source == "" {
			return
		}
		clause := langspec.FirstChildOfType(stmt, "import_clause")
		if clause == nil {
			return
		}
		langspec.ForEachNamedChild(clause, func(c *sitter.Node) {
			switch c.Type() {
			case "identifier":
				out = append(out, langspec.Import{Local: c.Content(src), Path: source})
			case "named_imports":
				langspec.ForEachNamedChild(c, func(spec *sitter.Node) {
					if spec.Type() != "import_specifier" {
						return
					}
					local := langspec.FieldText(spec, "alias", src)
					if local == "" {
						local = langspec.FieldText(spec, "name", src)
					}
					if local != "" {
						out = append(out, langspec.Import{Local: local, Path: source})
					}
				})
			}
		})
	})
	return out
}

func typeAnnotationText(annot *sitter.Node, src []byte) string {
	if annot == nil {
		return ""
	}
	if annot.Type() == "type_annotation" {
		if annot.NamedChildCount() == 0 {
			return ""
		}
		return annot.NamedChild(0).Content(src)
	}
	return annot.Content(src)
}
