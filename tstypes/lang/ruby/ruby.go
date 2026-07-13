package ruby

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/parser/tsitter/ruby"
	"github.com/winezer0/semantic/tstypes/langspec"
)

func RubySpec() *langspec.LangSpec {
	grammar := ruby.GetLanguage()
	return &langspec.LangSpec{
		ProviderName: "ruby-types",
		Languages:    []string{"ruby"},
		GrammarFor:   func(string) *sitter.Language { return grammar },
		TypeDeclTypes: map[string]bool{
			"class":  true,
			"module": true,
		},
		FuncDeclTypes: map[string]bool{
			"method":           true,
			"singleton_method": true,
		},
		SelfName:     "self",
		TypeDeclName: langspec.NameField,
		Supertypes:   rubySupertypes,
		Fields:       rubyFields,
		Params:       rubyParams,
		ReturnType:   nil,
		LocalBinding: rubyLocalBinding,
		Call:         rubyCall,
		NewExprType:  rubyNewExprType,
		FieldRef: func(n *sitter.Node, src []byte) (string, bool) {
			if n.Type() != "instance_variable" {
				return "", false
			}
			return n.Content(src), true
		},
		Imports: nil,
		SupertypeKinds: map[basetypes.NodeKind]bool{
			basetypes.KindType:      true,
			basetypes.KindInterface: true,
			basetypes.KindPackage:   true,
		},
	}
}

// rubySupertypes 解析Ruby类定义的父类和 mixin 引入，提取 extends 和 implements 关系
func rubySupertypes(n *sitter.Node, src []byte) []langspec.SuperRef {
	var out []langspec.SuperRef
	if n.Type() == "class" {
		if sup := n.ChildByFieldName("superclass"); sup != nil {
			if name := rubyConstantText(sup, src); name != "" {
				out = append(out, langspec.SuperRef{Name: name, Kind: basetypes.EdgeExtends, Line: langspec.NodeLine(sup)})
			}
		}
	}
	body := rubyBody(n)
	if body == nil {
		return out
	}
	langspec.ForEachNamedChild(body, func(c *sitter.Node) {
		if c.Type() != "call" {
			return
		}
		if c.ChildByFieldName(basetypes.MetaReceiver) != nil {
			return
		}
		method := langspec.FieldText(c, "method", src)
		if method != "include" && method != "extend" && method != "prepend" {
			return
		}
		args := c.ChildByFieldName("arguments")
		if args == nil {
			return
		}
		langspec.ForEachNamedChild(args, func(a *sitter.Node) {
			if name := rubyConstantText(a, src); name != "" {
				out = append(out, langspec.SuperRef{Name: name, Kind: basetypes.EdgeImplements, Line: langspec.NodeLine(a)})
			}
		})
	})
	return out
}

func rubyBody(n *sitter.Node) *sitter.Node {
	if body := n.ChildByFieldName("body"); body != nil {
		return body
	}
	return langspec.FirstChildOfType(n, "body_statement")
}

func rubyConstantText(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "constant":
		return n.Content(src)
	case "scope_resolution", "superclass":
		for i := int(n.NamedChildCount()) - 1; i >= 0; i-- {
			if c := n.NamedChild(i); c.Type() == "constant" || c.Type() == "scope_resolution" {
				return rubyConstantText(c, src)
			}
		}
	}
	return ""
}

// rubyFields 从Ruby类/模块体中提取实例变量字段，通过 @ivar = Const.new 推导类型
func rubyFields(n *sitter.Node, src []byte) []langspec.Binding {
	body := rubyBody(n)
	if body == nil {
		return nil
	}
	var out []langspec.Binding
	var visit func(node *sitter.Node)
	visit = func(node *sitter.Node) {
		if node == nil {
			return
		}
		switch node.Type() {
		case "class", "module":
			return
		case "assignment":
			left := node.ChildByFieldName("left")
			right := node.ChildByFieldName("right")
			if left != nil && right != nil && left.Type() == "instance_variable" {
				if typ := rubyNewExprType(right, src); typ != "" {
					out = append(out, langspec.Binding{Name: left.Content(src), Type: typ, Line: langspec.NodeLine(left)})
				}
			}
		}
		langspec.ForEachNamedChild(node, visit)
	}
	langspec.ForEachNamedChild(body, visit)
	return out
}

// rubyParams 从Ruby方法中提取参数列表
func rubyParams(fn *sitter.Node, src []byte) []langspec.Binding {
	params := fn.ChildByFieldName("parameters")
	if params == nil {
		return nil
	}
	var out []langspec.Binding
	langspec.ForEachNamedChild(params, func(p *sitter.Node) {
		name := ""
		switch p.Type() {
		case "identifier":
			name = p.Content(src)
		case "optional_parameter", "keyword_parameter":
			name = langspec.FieldText(p, "name", src)
		}
		if name != "" {
			out = append(out, langspec.Binding{Name: name, Line: langspec.NodeLine(p)})
		}
	})
	return out
}

func rubyLocalBinding(n *sitter.Node, src []byte) (langspec.LocalBind, bool) {
	if n.Type() != "assignment" {
		return langspec.LocalBind{}, false
	}
	left := n.ChildByFieldName("left")
	if left == nil {
		return langspec.LocalBind{}, false
	}
	init := n.ChildByFieldName("right")
	switch left.Type() {
	case "identifier":
		return langspec.LocalBind{Name: left.Content(src), Init: init}, true
	case "instance_variable":
		return langspec.LocalBind{Name: left.Content(src), Init: init, Field: true}, true
	}
	return langspec.LocalBind{}, false
}

func rubyCall(n *sitter.Node, src []byte) (*sitter.Node, string, bool) {
	if n.Type() != "call" {
		return nil, "", false
	}
	recv := n.ChildByFieldName(basetypes.MetaReceiver)
	if recv == nil {
		return nil, "", false
	}
	method := langspec.FieldText(n, "method", src)
	if method == "" || method == "new" {
		return nil, "", false
	}
	return recv, method, true
}

func rubyNewExprType(n *sitter.Node, src []byte) string {
	if n.Type() != "call" {
		return ""
	}
	if langspec.FieldText(n, "method", src) != "new" {
		return ""
	}
	recv := n.ChildByFieldName(basetypes.MetaReceiver)
	if recv == nil {
		return ""
	}
	name := rubyConstantText(recv, src)
	if i := strings.LastIndex(name, "::"); i >= 0 {
		name = name[i+2:]
	}
	return name
}
