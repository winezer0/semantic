package goanalysis

import (
	"context"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"golang.org/x/tools/go/packages"
)

// enrichImplements uses go/types type information to confirm existing EdgeImplements edges.
func (p *Provider) enrichImplements(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]string) int {
	confirmed := 0

	// Collect interface types from all loaded packages.
	ifaceTypes := make(map[string]*types.Interface) // Gortex 节点 ID → interface 类型
	for obj, nodeID := range objToNode {
		if tn, ok := obj.(*types.TypeName); ok {
			if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
				ifaceTypes[nodeID] = iface
			}
		}
	}

	// Iterate existing EdgeImplements edges, confirm those with confidence < 1.0.
	for e := range memstore.MustReadEdgesByKind(context.Background(), g, basetypes.EdgeImplements) {
		fromNode := memstore.MustReadNode(context.Background(), g, e.From)
		if fromNode == nil || fromNode.Language != basetypes.LanguageGo {
			continue
		}
		if e.Confidence >= 1.0 {
			continue
		}

		if _, ok := ifaceTypes[e.To]; ok {
			enrich.ConfirmEdgeInStore(ctx, g, e, p.Name())
			confirmed++
		}
	}

	return confirmed
}

// addMissingImplements uses go/types to discover interface implementations that tree-sitter failed to identify.
func (p *Provider) addMissingImplements(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]string, absRoot string) int {
	added := 0

	// Collect interface types and concrete types.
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

	// Check every (concrete type, interface) pair.
	for _, c := range concretes {
		for _, i := range ifaces {
			if c.nodeID == i.nodeID {
				continue
			}
			// Check both T and *T.
			if types.Implements(c.typ, i.iface) || types.Implements(types.NewPointer(c.typ), i.iface) {
				existing := enrich.FindMatchingEdge(g, c.nodeID, i.nodeID, basetypes.EdgeImplements)
				if existing == nil {
					cNode := memstore.MustReadNode(context.Background(), g, c.nodeID)
					if cNode != nil {
						if edge := enrich.AddSemanticEdge(ctx, g, c.nodeID, i.nodeID, basetypes.EdgeImplements,
							cNode.FilePath, cNode.StartLine, p.Name(), basetypes.OriginLSPDispatch); edge != nil {
							added++
						}
					}
				}
			}
		}
	}

	return added
}
