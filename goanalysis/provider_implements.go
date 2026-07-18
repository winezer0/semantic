package goanalysis

import (
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"golang.org/x/tools/go/packages"
)

// enrichImplements 利用 go/types 类型信息确认已有的 EdgeImplements 边。
func (p *Provider) enrichImplements(g memstore.Store, pkgs []*packages.Package, objToNode map[types.Object]string) int {
	confirmed := 0

	// 收集所有已加载包中的接口类型。
	ifaceTypes := make(map[string]*types.Interface) // Gortex 节点 ID → interface 类型
	for obj, nodeID := range objToNode {
		if tn, ok := obj.(*types.TypeName); ok {
			if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
				ifaceTypes[nodeID] = iface
			}
		}
	}

	// 遍历已有的 EdgeImplements 边，确认置信度 < 1.0 的边。
	for e := range g.EdgesByKind(basetypes.EdgeImplements) {
		fromNode := g.GetNode(e.From)
		if fromNode == nil || fromNode.Language != basetypes.LanguageGo {
			continue
		}
		if e.Confidence >= 1.0 {
			continue
		}

		if _, ok := ifaceTypes[e.To]; ok {
			enrich.ConfirmEdgeInStore(g, e, p.Name())
			confirmed++
		}
	}

	return confirmed
}

// addMissingImplements 利用 go/types 发现 tree-sitter 未能识别的接口实现。
func (p *Provider) addMissingImplements(g memstore.Store, pkgs []*packages.Package, objToNode map[types.Object]string, absRoot string) int {
	added := 0

	// 收集接口类型和具体类型。
	type ifaceEntry struct {
		nodeID string
		iface  *types.Interface
	}
	type concreteEntry struct {
		nodeID string
		typ    types.Type
		obj    types.Object
	}

	var ifaces []ifaceEntry
	var concretes []concreteEntry

	for obj, nodeID := range objToNode {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
			ifaces = append(ifaces, ifaceEntry{nodeID: nodeID, iface: iface})
		} else {
			concretes = append(concretes, concreteEntry{nodeID: nodeID, typ: tn.Type(), obj: obj})
		}
	}

	// 检查每个 (具体类型, 接口) 对。
	for _, c := range concretes {
		for _, i := range ifaces {
			if c.nodeID == i.nodeID {
				continue
			}
			// 同时检查 T 和 *T。
			if types.Implements(c.typ, i.iface) || types.Implements(types.NewPointer(c.typ), i.iface) {
				existing := enrich.FindMatchingEdge(g, c.nodeID, i.nodeID, basetypes.EdgeImplements)
				if existing == nil {
					cNode := g.GetNode(c.nodeID)
					if cNode != nil {
						if edge := enrich.AddSemanticEdge(g, c.nodeID, i.nodeID, basetypes.EdgeImplements,
							cNode.FilePath, cNode.StartLine, p.Name()); edge != nil {
							added++
						}
					}
				}
			}
		}
	}

	return added
}
