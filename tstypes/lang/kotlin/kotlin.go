package kotlin

import (
	"strings"

	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/kotlin"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func KotlinSpec() *langspec.LangSpec {
	grammar := kotlin.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "kotlin-types",
		Languages:    []string{"kotlin"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class_declaration":     true,
			"interface_declaration": true,
			"object_declaration":    true,
		},
		FuncDeclTypes: map[string]bool{
			"function_declaration": true,
		},
		SelfName:     "this",
		TypeDeclName: ktTypeName,
		Supertypes:   ktSupertypes,
		Fields:       ktFields,
		Params:       ktParams,
		ReturnType:   ktReturnType,
		LocalBinding: ktLocalBinding,
		Call:         ktCall,
		NewExprType:  ktNewExprType,
		FieldRef:     ktFieldRef,
		Imports:      ktImports,
	}
}

// ktTypeName 从 Kotlin 类型声明节点中提取类型名。
// Kotlin 的 class_declaration 将类型名存储在 type_identifier 子节点中，
// 而非 "name" 字段（与 Java 等不同），因此需要自定义提取逻辑。
func ktTypeName(n *sitter.Node, src []byte) string {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "type_identifier" {
			return c.Content(src)
		}
	}
	return ""
}

// ktSupertypes 解析Kotlin类/接口的父类型（extends/implements），
// 从 class_declaration 的 delegation_specifier 中提取类型名。
// Kotlin 使用冒号统一表示继承和实现，不区分 extends/implements，
// 由运行时根据目标节点类型自动判定。
// delegation_specifier 可能直接包含 user_type，也可能通过 constructor_invocation 嵌套 user_type。
func ktSupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	langspec.ForEachNamedChild(n, func(c *sitter.Node) {
		if c.Type() != "delegation_specifier" {
			return
		}
		// 尝试直接查找 user_type 子节点
		if ut := langspec.ChildByType(c, "user_type"); ut != nil {
			out = append(out, langspec.SuperRef{
				Name: ut.Content(src),
				Kind: "",
				Line: langspec.NodeLine(ut),
			})
			return
		}
		// 处理 constructor_invocation → user_type 的嵌套结构（如 VulnChild()）
		if inv := langspec.ChildByType(c, "constructor_invocation"); inv != nil {
			if ut := langspec.ChildByType(inv, "user_type"); ut != nil {
				out = append(out, langspec.SuperRef{
					Name: ut.Content(src),
					Kind: "",
					Line: langspec.NodeLine(ut),
				})
			}
		}
	})
	return out
}

// ktFields 从Kotlin类体中提取属性声明（property_declaration）。
func ktFields(n *sitter.Node, src []byte) []langspec.Binding {
	// 查找 class_body 子节点
	var body *sitter.Node
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if n.NamedChild(i).Type() == "class_body" {
			body = n.NamedChild(i)
			break
		}
	}
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "property_declaration" {
			return
		}
		name := ""
		typ := ""
		// variable_declaration 中包含名称和可选的类型
		for j := 0; j < int(c.NamedChildCount()); j++ {
			d := c.NamedChild(j)
			if d.Type() == "variable_declaration" {
				name = ktExtractVarName(d, src)
				typ = ktExtractVarType(d, src)
				break
			}
		}
		if name == "" {
			return
		}
		out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(c)})
	})
	return out
}

// ktExtractVarName 从 variable_declaration 中提取变量名
func ktExtractVarName(d *sitter.Node, src []byte) string {
	for i := 0; i < int(d.NamedChildCount()); i++ {
		if d.NamedChild(i).Type() == "simple_identifier" {
			return d.NamedChild(i).Content(src)
		}
	}
	return ""
}

// ktExtractVarType 从 variable_declaration 中提取类型名
func ktExtractVarType(d *sitter.Node, src []byte) string {
	for i := 0; i < int(d.NamedChildCount()); i++ {
		if d.NamedChild(i).Type() == "user_type" {
			return d.NamedChild(i).Content(src)
		}
	}
	return ""
}

// ktParams 从Kotlin函数中提取参数列表。
func ktParams(fn *sitter.Node, src []byte) []langspec.Binding {
	// 查找 function_value_parameters
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() != "function_value_parameters" {
			continue
		}
		var out []langspec.Binding
		langspec.ForEachNamedChild(c, func(p *sitter.Node) {
			if p.Type() != "parameter" {
				return
			}
			// 参数名在 simple_identifier 子节点中
			name := ""
			typ := ""
			langspec.ForEachNamedChild(p, func(child *sitter.Node) {
				if child.Type() == "simple_identifier" {
					name = child.Content(src)
				} else if child.Type() == "user_type" {
					typ = child.Content(src)
				}
			})
			if name == "" {
				return
			}
			out = append(out, langspec.Binding{Name: name, Type: typ, Line: langspec.NodeLine(p)})
		})
		return out
	}
	return nil
}

// ktReturnType 从Kotlin函数声明中提取返回类型。
func ktReturnType(fn *sitter.Node, src []byte) string {
	// Kotlin函数返回类型在 function_declaration 的 type_identifier 子节点中
	for i := 0; i < int(fn.NamedChildCount()); i++ {
		c := fn.NamedChild(i)
		if c.Type() == "type_identifier" || c.Type() == "user_type" {
			return c.Content(src)
		}
	}
	return ""
}

// ktLocalBinding 从Kotlin局部变量声明和赋值中提取绑定信息。
func ktLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	if n.Type() != "property_declaration" {
		return langspec.LocalBind{}, false
	}
	// 只处理顶层 property_declaration 中的变量声明
	name := ""
	declType := ""
	var init *sitter.Node
	langspec.ForEachNamedChild(n, func(d *sitter.Node) {
		if d.Type() == "variable_declaration" {
			name = langspec.FieldText(d, "name", src)
			for k := 0; k < int(d.NamedChildCount()); k++ {
				if d.NamedChild(k).Type() == "user_type" {
					declType = d.NamedChild(k).Content(src)
				}
			}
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

// ktCall 从Kotlin调用表达式中提取接收者和方法名。
func ktCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call_expression" {
		return nil, "", false
	}
	// 查找 navigation_expression（即 receiver.method 形式的调用）
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() != "navigation_expression" {
			continue
		}
		// 第一个子节点是 receiver
		recv := c.NamedChild(0)
		if recv == nil {
			return nil, "", false
		}
		// 查找 navigation_suffix 中的方法名（第一个 simple_identifier 子节点）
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

// ktNewExprType 从Kotlin构造表达式（`Svc()`）中提取类型名。
// Kotlin没有 new 关键字，构造调用是 call_expression → simple_identifier。
func ktNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "call_expression" {
		return ""
	}
	// 如果 call_expression 的第一个子节点是 simple_identifier 而非 navigation_expression，
	// 且不是 this/super 调用，则视为构造调用
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "simple_identifier" {
			name := c.Content(src)
			if name == "this" || name == "super" {
				return ""
			}
			return name
		}
	}
	return ""
}

// ktFieldRef 从Kotlin属性访问表达式（this.property）中提取字段名。
func ktFieldRef(n *sitter.Node, src []byte) (string, bool) {
	if n.Type() != "navigation_expression" {
		return "", false
	}
	// 检查 receiver 是否为 this（可以是 this_expression 或 simple_identifier）
	recv := n.NamedChild(0)
	if recv == nil {
		return "", false
	}
	isThis := recv.Type() == "this_expression" || recv.Content(src) == "this"
	if !isThis {
		return "", false
	}
	// 提取 navigation_suffix 中的属性名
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

// ktImports 解析Kotlin import 语句，提取导入别名与路径映射。
func ktImports(root *sitter.Node, src []byte) []langspec.Import {
	var out []langspec.Import
	langspec.ForEachNamedChild(root, func(c *sitter.Node) {
		if c.Type() != "import_list" {
			return
		}
		langspec.ForEachNamedChild(c, func(imp *sitter.Node) {
			if imp.Type() != "import_header" {
				return
			}
			// 提取完整 import 路径
			for j := 0; j < int(imp.NamedChildCount()); j++ {
				d := imp.NamedChild(j)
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
	})
	return out
}
