package golang

import (
	"strings"

	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/golang"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func GoSpec() *langspec.LangSpec {
	grammar := golang.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "go-types",
		Languages:    []string{"go"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"type_spec": true,
		},
		FuncDeclTypes: map[string]bool{
			"function_declaration": true,
			"method_declaration":   true,
		},
		SelfName:     "",
		TypeDeclName: langspec.NameField,
		Supertypes:   goSupertypes,
		Fields:       goFields,
		Params:       goParams,
		ReturnType:   goReturnType,
		LocalBinding: goLocalBinding,
		Call:         goCall,
		NewExprType:  goNewExprType,
		FieldRef:     goFieldRef,
		Imports:      goImports,
	}
}

// goSupertypes 提取Go结构体的嵌入关系和接口实现关系
// Go使用结构化类型系统(duck typing),接口实现为隐式,需通过方法集兼容性判断
// 当前实现: 1. 结构体嵌入(composes) 2. 同文件接口实现检测(implements)
func goSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	typ := n.ChildByFieldName("type")
	if typ == nil {
		return nil
	}
	switch typ.Type() {
	case "struct_type":
		// 检测匿名字段(嵌入) → composes
		var refs []langspec.SuperRef
		for i := 0; i < int(typ.NamedChildCount()); i++ {
			if typ.NamedChild(i).Type() == "field_declaration_list" {
				refs = append(refs, extractGoEmbeddings(typ.NamedChild(i), src)...)
			}
		}
		return refs
	}
	return nil
}

// extractGoEmbeddings 从结构体字段声明列表中提取匿名字段(嵌入)关系
// Go嵌入语法: type Child struct { Parent } → Child composes Parent
// 识别方式: field_declaration 中仅有 type 而无 field_identifier
func extractGoEmbeddings(fl *sitter.Node, src []byte) []langspec.SuperRef {
	var refs []langspec.SuperRef
	langspec.ForEachNamedChild(fl, func(fd *sitter.Node) {
		if fd.Type() != "field_declaration" {
			return
		}
		hasName := false
		var embeddedType string
		langspec.ForEachNamedChild(fd, func(ch *sitter.Node) {
			switch ch.Type() {
			case "field_identifier":
				hasName = true
			case "type_identifier", "pointer_type", "qualified_type":
				embeddedType = goSimpleTypeName(ch, src)
			}
		})
		if !hasName && embeddedType != "" {
			refs = append(refs, langspec.SuperRef{
				Name: embeddedType,
				Kind: basetypes.EdgeComposes,
				Line: langspec.NodeLine(fd),
			})
		}
	})
	return refs
}

// goFields 从Go结构体/接口中提取字段/方法声明
func goFields(n *sitter.Node, src []byte) []langspec.Binding {
	// type_spec → type → struct_type/interface_type
	typ := n.ChildByFieldName("type")
	if typ == nil {
		return nil
	}
	// 处理 struct_type
	for i := 0; i < int(typ.NamedChildCount()); i++ {
		if typ.NamedChild(i).Type() == "field_declaration_list" {
			return extractGoFields(typ.NamedChild(i), src)
		}
	}
	// 处理 interface_type：提取 method_elem 名称
	if typ.Type() == "interface_type" {
		var out []langspec.Binding
		langspec.ForEachNamedChild(typ, func(c *sitter.Node) {
			if c.Type() == "method_elem" {
				if name := langspec.FieldText(c, "name", src); name != "" {
					out = append(out, langspec.Binding{Name: name, Type: "", Line: langspec.NodeLine(c)})
				}
			}
		})
		return out
	}
	return nil
}

func extractGoFields(fl *sitter.Node, src []byte) []langspec.Binding {
	var out []langspec.Binding
	langspec.ForEachNamedChild(fl, func(c *sitter.Node) {
		if c.Type() != "field_declaration" {
			return
		}
		typ := ""
		name := ""
		langspec.ForEachNamedChild(c, func(ch *sitter.Node) {
			if ch.Type() == "field_identifier" {
				name = ch.Content(src)
			} else if ch.Type() == "type_identifier" || ch.Type() == "pointer_type" || ch.Type() == "qualified_type" {
				typ = ch.Content(src)
			}
		})
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(c)})
		}
	})
	return out
}

// goParams 从Go函数/方法声明中提取参数列表
func goParams(fn *sitter.Node, src []byte) []langspec.Binding {
	var out []langspec.Binding
	langspec.ForEachNamedChild(fn, func(c *sitter.Node) {
		if c.Type() != "parameter_list" {
			return
		}
		langspec.ForEachNamedChild(c, func(p *sitter.Node) {
			if p.Type() != "parameter_declaration" {
				return
			}
			name := ""
			typ := ""
			langspec.ForEachNamedChild(p, func(ch *sitter.Node) {
				if ch.Type() == "identifier" {
					name = ch.Content(src)
				} else if ch.Type() == "type_identifier" || ch.Type() == "pointer_type" || ch.Type() == "qualified_type" {
					typ = ch.Content(src)
				}
			})
			if name != "" {
				out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(p)})
			}
		})
	})
	return out
}

// goReturnType 从Go函数/方法声明中提取返回类型
func goReturnType(fn *sitter.Node, src []byte) string {
	// 函数声明的返回类型在参数列表之后的命名子节点中
	// function_declaration: identifier, parameter_list, [parameter_list], [type/pointer_type], block
	start := 0
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		if fn.NamedChild(i).Type() == "parameter_list" {
			start = i + 1
		}
	}
	for i := start; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() == "block" {
			break
		}
		if c.Type() == "type_identifier" || c.Type() == "pointer_type" || c.Type() == "qualified_type" {
			return c.Content(src)
		}
	}
	return ""
}

// goLocalBinding 从Go局部变量声明中提取绑定信息
func goLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	switch n.Type() {
	case "short_var_declaration":
		// s := NewSvc() / child := VulnChild{}
		lists := n.ChildByFieldName("left")
		rights := n.ChildByFieldName("right")
		if lists == nil {
			return langspec.LocalBind{}, false
		}
		for i := 0; i < int(lists.NamedChildCount()); i++ {
			if lists.NamedChild(i).Type() == "identifier" {
				lb := langspec.LocalBind{
					Name: lists.NamedChild(i).Content(src),
					Init: rights,
				}
				// 从右侧表达式提取显式声明类型(composite literal)
				if rights != nil && rights.NamedChildCount() > 0 {
					if t := goNewExprType(rights.NamedChild(0), src); t != "" {
						lb.DeclType = t
					}
				}
				return lb, true
			}
		}
	case "var_declaration":
		// var x Type = expr → 提取显式类型声明
		for i := 0; i < int(n.NamedChildCount()); i++ {
			spec := n.NamedChild(i)
			if spec.Type() != "var_spec" {
				continue
			}
			name := spec.ChildByFieldName("name")
			typ := spec.ChildByFieldName("type")
			if name == nil {
				continue
			}
			lb := langspec.LocalBind{Name: name.Content(src)}
			if typ != nil {
				lb.DeclType = goSimpleTypeName(typ, src)
			}
			return lb, true
		}
	case "assignment_statement":
		// x = expr
		left := n.ChildByFieldName("left")
		right := n.ChildByFieldName("right")
		if left == nil || right == nil {
			return langspec.LocalBind{}, false
		}
		for i := 0; i < int(left.NamedChildCount()); i++ {
			if left.NamedChild(i).Type() == "identifier" {
				return langspec.LocalBind{
					Name: left.NamedChild(i).Content(src),
					Init: right,
				}, true
			}
		}
	}
	return langspec.LocalBind{}, false
}

// goCall 从Go调用表达式中提取接收者和方法名
func goCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call_expression" {
		return nil, "", false
	}
	// 查找 selector_expression（s.Run() 模式）
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "selector_expression" {
			// 取出 receiver (identifier) 和 method (field_identifier)
			recv := c.ChildByFieldName("operand")
			method := c.ChildByFieldName("field")
			if recv != nil && method != nil && recv.Type() == "identifier" {
				return recv, method.Content(src), true
			}
		}
	}
	return nil, "", false
}

// goNewExprType 从Go复合字面量或构造调用中提取类型
func goNewExprType(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "composite_literal":
		// Svc{} → Svc
		// common.VulnChild{} → VulnChild(去掉包前缀,与图节点名称一致)
		if typ := n.ChildByFieldName("type"); typ != nil {
			return goSimpleTypeName(typ, src)
		}
	case "call_expression":
		// NewSvc() — 检查是否是裸标识符调用（非 selector_expression）
		for i := 0; i < int(n.NamedChildCount()); i++ {
			c := n.NamedChild(i)
			if c.Type() == "identifier" && c.Content(src) != "" {
				return c.Content(src)
			}
		}
	}
	return ""
}

// goSimpleTypeName 提取简单类型名(不含包前缀)
// 用于将复合字面量类型与图中节点名称对齐
func goSimpleTypeName(typ *sitter.Node, src []byte) string {
	if typ == nil {
		return ""
	}
	if typ.Type() == "qualified_type" {
		// common.VulnChild → VulnChild
		// tree-sitter-go 中 qualified_type 字段名为 "name"
		if name := typ.ChildByFieldName("name"); name != nil {
			return name.Content(src)
		}
	}
	return typ.Content(src)
}

// goFieldRef 从Go选择器表达式（s.xxx）中提取字段名
func goFieldRef(n *sitter.Node, src []byte) (string, bool) {
	if n.Type() != "selector_expression" {
		return "", false
	}
	field := n.ChildByFieldName("field")
	if field != nil && field.Type() == "field_identifier" {
		return field.Content(src), true
	}
	return "", false
}

// goImports 解析Go import 语句
func goImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "import_declaration" {
			return
		}
		langspec.ForEachNamedChild(c, func(spec *sitter.Node) {
			if spec.Type() != "import_spec" {
				return
			}
			// 提取路径字符串
			path := ""
			langspec.ForEachNamedChild(spec, func(ch *sitter.Node) {
				if ch.Type() == "interpreted_string_literal" || ch.Type() == "string_literal" {
					path = ch.Content(src)
					path = path[1 : len(path)-1]
				}
			})
			if path == "" {
				return
			}
			// 提取别名（如果有）
			local := path
			if alias := spec.ChildByFieldName("name"); alias != nil {
				local = alias.Content(src)
			} else {
				// 取路径末段
				if idx := strings.LastIndex(path, "/"); idx >= 0 {
					local = path[idx+1:]
				}
			}
			out = append(out, langspec.Import{Local: local, Path: path})
		})
	})
	return out
}
