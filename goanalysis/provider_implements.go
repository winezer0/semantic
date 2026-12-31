package goanalysis

import (
	"context"
	"fmt"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"golang.org/x/tools/go/packages"
)

// enrichImplements uses go/types type information to confirm existing EdgeImplements edges.
func (p *Provider) enrichImplements(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]*basetypes.Node) (int, error) {
	confirmed := 0

	// Collect compiler types for the declarations represented in the graph.
	ifaceTypes := make(map[string]*types.Interface)
	declaredTypes := make(map[string]types.Type)
	for obj, node := range objToNode {
		typeName, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		declaredTypes[node.ID] = typeName.Type()
		if iface, ok := typeName.Type().Underlying().(*types.Interface); ok {
			ifaceTypes[node.ID] = iface
		}
	}

	// Iterate existing EdgeImplements edges, confirm those with confidence < 1.0.
	edges, err := g.EdgesByKindContext(ctx, basetypes.EdgeImplements)
	if err != nil {
		return 0, fmt.Errorf("read implements edges: %w", err)
	}
	for _, e := range edges {
		fromNode, err := g.GetNodeContext(ctx, e.From)
		if err != nil {
			return 0, fmt.Errorf("read implements source node: %w", err)
		}
		if fromNode == nil || fromNode.Language != basetypes.LanguageGo {
			continue
		}
		if basetypes.OriginScore(e.Origin) >= basetypes.OriginScore(basetypes.OriginLSPResolved) {
			continue
		}

		iface, ifaceKnown := ifaceTypes[e.To]
		implementation, implementationKnown := declaredTypes[e.From]
		if !ifaceKnown || !implementationKnown {
			continue
		}
		if goTypeImplements(implementation, iface) {
			if err := enrich.ConfirmEdgeInStore(ctx, g, e, p.Name()); err != nil {
				return confirmed, fmt.Errorf("confirm implementation edge: %w", err)
			}
			confirmed++
			continue
		}
		if relationSubtype, _ := e.Meta[basetypes.MetaRelationSubtype].(string); relationSubtype == basetypes.RelationSubtypeInferredMethodSet {
			if _, err := enrich.RemoveEdgeExact(ctx, g, e); err != nil {
				return confirmed, fmt.Errorf("remove invalid inferred implementation edge: %w", err)
			}
		}
	}

	return confirmed, nil
}

// goTypeImplements matches Go's method-set rule for value and pointer receivers.
func goTypeImplements(implementation types.Type, iface *types.Interface) bool {
	return implementation != nil && iface != nil && (types.Implements(implementation, iface) || types.Implements(types.NewPointer(implementation), iface))
}

// addMissingImplements uses go/types to discover interface implementations that tree-sitter failed to identify.
func (p *Provider) addMissingImplements(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]*basetypes.Node, absRoot string) (int, error) {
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

	for obj, node := range objToNode {
		tn, ok := obj.(*types.TypeName)
		if !ok {
			continue
		}
		if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
			ifaces = append(ifaces, ifaceEntry{nodeID: node.ID, iface: iface})
		} else {
			concretes = append(concretes, concreteEntry{nodeID: node.ID, typ: tn.Type(), obj: obj})
		}
	}

	// Check every (concrete type, interface) pair.
	for _, c := range concretes {
		for _, i := range ifaces {
			if c.nodeID == i.nodeID {
				continue
			}
			// Check both T and *T.
			if goTypeImplements(c.typ, i.iface) {
				existing, err := enrich.FindMatchingEdge(ctx, g, c.nodeID, i.nodeID, basetypes.EdgeImplements)
				if err != nil {
					return 0, fmt.Errorf("find implements edge: %w", err)
				}
				if existing == nil {
					cNode, err := g.GetNodeContext(ctx, c.nodeID)
					if err != nil {
						return 0, fmt.Errorf("read concrete node: %w", err)
					}
					if cNode != nil {
						_, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
							From: c.nodeID, To: i.nodeID, Kind: basetypes.EdgeImplements,
							SourceFile: cNode.FilePath, Line: cNode.StartLine,
							Provider: p.Name(), Origin: basetypes.OriginLSPDispatch,
						})
						if err != nil {
							return added, fmt.Errorf("persist implements edge: %w", err)
						}
						added++
					}
				}
			}
		}
	}

	return added, nil
}
