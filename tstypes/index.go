package tstypes

import "github.com/winezer0/parser/basetypes"

// fileIndex 单文件视图索引，用于应用阶段将语法解析事实与图数据关联匹配
type fileIndex struct {
	facts   *fileFacts
	imports map[string]string // 导入别名 → 原始导入路径
	types   map[string]*basetypes.Node
	// superTypes 存储当前文件内所有符合语言扩展父类类型的节点（例如Ruby模块）；
	// 若语言未扩展父类类型，则与types共享同一份数据。
	superTypes map[string]*basetypes.Node
	funcs      []*basetypes.Node // 当前文件所有函数/方法节点，用于行号范围匹配
}

// enclosingCallable 查找包含指定行号的最内层函数/方法节点
func (idx *fileIndex) enclosingCallable(line int) *basetypes.Node {
	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range idx.funcs {
		if n.StartLine <= line && line <= n.EndLine {
			if size := n.EndLine - n.StartLine; size < bestSize {
				best = n
				bestSize = size
			}
		}
	}
	return best
}
