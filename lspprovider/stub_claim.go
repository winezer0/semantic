package lspprovider

import (
	"github.com/winezer0/parser/basetypes"
)

// isEnrichableNode 判断节点是否属于 Enrich 主流程会处理的符号节点。
// 排除 file 和 import 类型，其余全部为可增强节点。
func isEnrichableNode(n *basetypes.Node) bool {
	if n == nil {
		return false
	}
	return n.Kind != basetypes.KindFile && n.Kind != basetypes.KindImport
}

// collectFileTargets 按文件聚合可增强节点，供 hover 阶段按文件生命周期并发处理。
func collectFileTargets(nodes []*basetypes.Node) []*fileTargets {
	fileList := make([]*fileTargets, 0)
	fileIndex := make(map[string]*fileTargets)
	for _, n := range nodes {
		if n == nil {
			continue
		}
		ft := fileIndex[n.FilePath]
		if ft == nil {
			ft = &fileTargets{rel: n.FilePath}
			fileIndex[n.FilePath] = ft
			fileList = append(fileList, ft)
		}
		ft.nodes = append(ft.nodes, n)
	}
	return fileList
}

// fileTargets 按文件分组的增强节点集合。
type fileTargets struct {
	rel   string
	nodes []*basetypes.Node
}

// enrichTarget 存储引用确认阶段的目标信息。
type enrichTarget struct {
	node *basetypes.Node
	edge *basetypes.Edge
}
