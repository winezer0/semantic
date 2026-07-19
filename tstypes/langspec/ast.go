package langspec

import (
	sitter "github.com/winezer0/parser/tsitter"
)

// NodeLine 获取语法树节点起始行号，转换为从1开始计数的行号
func NodeLine(n *sitter.Node) int {
	return int(n.StartPoint().Row) + 1
}

// FieldText 读取节点指定命名字段的文本内容，字段不存在返回空字符串
func FieldText(n *sitter.Node, field string, src []byte) string {
	c := n.ChildByFieldName(field)
	if c == nil {
		return ""
	}
	return c.Content(src)
}

// NameField 通用读取name字段文本，所有语言类型声明节点统一使用该工具提取名称
func NameField(n *sitter.Node, src []byte) string {
	return FieldText(n, "name", src)
}

// FirstChildOfType 遍历节点所有命名子节点，返回第一个匹配指定节点类型的子节点，无匹配返回nil
func FirstChildOfType(n *sitter.Node, t string) *sitter.Node {
	if n == nil {
		return nil
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if c := n.NamedChild(i); c.Type() == t {
			return c
		}
	}
	return nil
}

// IdentifierLike 判断节点类型是否为纯标识符，可直接用于作用域变量名称查找
func IdentifierLike(t string) bool {
	switch t {
	case "identifier", "constant", "type_identifier", "variable_name", "local_variable":
		return true
	}
	return false
}

// ForEachNamedChild 遍历节点 n 的所有命名子节点，对每个子节点调用 fn。
// 消除各语言适配器中反复手写 for i := 0; i < int(n.NamedChildCount()); i++ 的重复模式。
func ForEachNamedChild(n *sitter.Node, fn func(c *sitter.Node)) {
	if n == nil {
		return
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		fn(n.NamedChild(i))
	}
}

// ChildByType 在节点的所有子节点（含匿名节点）中查找第一个类型匹配的节点。
// 与 FirstChildOfType 不同，本函数使用 Child(i) 而非 NamedChild(i)，可匹配匿名节点。
// 用于处理匿名子节点查找场景（如 Java extends_interfaces、C# base_list）。
func ChildByType(n *sitter.Node, t string) *sitter.Node {
	for i := 0; i < int(n.ChildCount()); i++ {
		if c := n.Child(i); c != nil && c.Type() == t {
			return c
		}
	}
	return nil
}
