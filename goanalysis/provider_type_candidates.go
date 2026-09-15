package goanalysis

import (
	"context"
	"fmt"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/semtypes"
	"golang.org/x/tools/go/packages"
)

const typeCandidateRejectedDiagnostic = "semantic type candidate limit rejected %d candidates"

// enrichNodeMetadata enriches node metadata with compiler type information.
func (p *Provider) enrichNodeMetadata(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]string, result *semtypes.EnrichResult) error {
	var stampedNodes []*basetypes.Node
	typeCandidates := make([]basetypes.TypeCandidate, 0)
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for _, obj := range pkg.TypesInfo.Defs {
			if obj == nil {
				continue
			}
			nodeID, ok := objToNode[obj]
			if !ok {
				continue
			}
			node, err := g.GetNodeContext(ctx, nodeID)
			if err != nil {
				return fmt.Errorf("read node %q: %w", nodeID, err)
			}
			if node == nil {
				continue
			}

			didStamp := false
			typeStr := types.TypeString(obj.Type(), nil)
			if typeStr != "" && typeStr != "invalid type" {
				enrich.EnrichNodeMeta(node, basetypes.MetaSemanticType, typeStr, p.Name())
				result.NodesEnriched++
				didStamp = true
			}
			if targetObj := goNamedTypeObject(obj.Type()); targetObj != nil && isTypeCandidateSource(node.Kind) {
				if targetID := objToNode[targetObj]; targetID != "" {
					role := basetypes.TypeCandidateValue
					if node.Kind == basetypes.KindParam {
						role = basetypes.TypeCandidateParameter
					}
					typeCandidates = append(typeCandidates, goSemanticTypeCandidate(node.ID, targetID, role, 0, typeStr))
				}
			}
			if fn, ok := obj.(*types.Func); ok {
				sig, ok := fn.Type().(*types.Signature)
				if ok && sig.Results().Len() > 0 {
					retType := types.TypeString(sig.Results(), nil)
					enrich.EnrichNodeMeta(node, basetypes.MetaReturnType, retType, p.Name())
					didStamp = true
					for position := 0; position < sig.Results().Len(); position++ {
						resultType := sig.Results().At(position).Type()
						if targetObj := goNamedTypeObject(resultType); targetObj != nil {
							if targetID := objToNode[targetObj]; targetID != "" {
								typeCandidates = append(typeCandidates, goSemanticTypeCandidate(node.ID, targetID, basetypes.TypeCandidateReturn, position, types.TypeString(resultType, nil)))
							}
						}
					}
				}
			}
			if didStamp {
				stampedNodes = append(stampedNodes, node)
			}
		}
	}
	if len(stampedNodes) > 0 {
		if err := g.AddBatchContext(ctx, stampedNodes, nil); err != nil {
			return fmt.Errorf("write stamped node metadata: %w", err)
		}
	}
	batch, err := enrich.AddTypeCandidates(ctx, g, typeCandidates, p.Name(), basetypes.OriginLSPResolved)
	if err != nil {
		return fmt.Errorf("add semantic type candidates: %w", err)
	}
	result.EdgesAdded += batch.Added
	appendTypeCandidateDiagnostics(result, batch)
	return nil
}

// appendTypeCandidateDiagnostics reports bounded candidate truncation at run scope.
func appendTypeCandidateDiagnostics(result *semtypes.EnrichResult, batch enrich.TypeCandidateBatchResult) {
	if result == nil || batch.Rejected == 0 {
		return
	}
	result.Diagnostics = append(result.Diagnostics, fmt.Sprintf(typeCandidateRejectedDiagnostic, batch.Rejected))
}

// goNamedTypeObject returns the named type object after removing pointer wrappers.
func goNamedTypeObject(value types.Type) *types.TypeName {
	for {
		switch typed := value.(type) {
		case *types.Pointer:
			value = typed.Elem()
		case *types.Named:
			return typed.Obj()
		default:
			return nil
		}
	}
}

// isTypeCandidateSource reports whether a graph node may own a semantic value candidate.
func isTypeCandidateSource(kind basetypes.NodeKind) bool {
	switch kind {
	case basetypes.KindParam, basetypes.KindField, basetypes.KindLocal, basetypes.KindVariable, basetypes.KindConstant:
		return true
	default:
		return false
	}
}

// goSemanticTypeCandidate constructs one resolved candidate from compiler evidence.
func goSemanticTypeCandidate(sourceID, targetID string, role basetypes.TypeCandidateRole, position int, raw string) basetypes.TypeCandidate {
	target := basetypes.ToNodeFromID(targetID)
	target.ID = targetID
	target.IsResolved = true
	return basetypes.TypeCandidate{
		SourceID: sourceID, Target: target,
		Role: role, ReturnPosition: position, Raw: raw,
		Evidence:       basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: basetypes.TypeEvidenceSourceGoTypes, Language: basetypes.LanguageGo},
		Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}
}
