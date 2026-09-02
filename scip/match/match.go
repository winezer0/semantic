// Package match provides pure helpers for matching SCIP nodes with graph candidates.
package match

import "github.com/winezer0/parser/basetypes"

// MatchLevel describes the relationship between two matching attributes.
type MatchLevel uint8

const (
	MatchUnknown MatchLevel = iota
	MatchExact
	MatchFamily
	MatchConflict
)

// NodeFamily is a coarse fallback grouping for node kinds.
type NodeFamily uint8

const (
	NodeFamilyUnknown NodeFamily = iota
	NodeFamilyBinding
	NodeFamilyCallable
	NodeFamilyType
	NodeFamilyValue
	NodeFamilyContainer
	NodeFamilyModule
)

// NodeInfo contains the node identity fields used during candidate matching.
type NodeInfo struct {
	ID          string
	Kind        basetypes.NodeKind
	ModuleClass basetypes.ModuleClass
	Name        string
	Owner       string
	Module      string
	Resolved    bool
}

// NodeInfoFromID extracts matchable identity fields from a unified node ID.
func NodeInfoFromID(nodeID string, moduleClass basetypes.ModuleClass) NodeInfo {
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	return NodeInfo{
		ID:          nodeID,
		Kind:        tn.NodeKind,
		ModuleClass: moduleClass,
		Name:        tn.Name,
		Owner:       tn.TypeName,
		Module:      tn.PkgName,
		Resolved:    tn.IsResolved,
	}
}

// NodeFamilyOf returns the coarse fallback family for a node kind.
func NodeFamilyOf(kind basetypes.NodeKind) NodeFamily {
	switch kind {
	case basetypes.KindParam, basetypes.KindLocal:
		return NodeFamilyBinding
	case basetypes.KindFunction, basetypes.KindMethod, basetypes.KindClosure, basetypes.KindMacro:
		return NodeFamilyCallable
	case basetypes.KindType, basetypes.KindInterface, basetypes.KindGenericParam:
		return NodeFamilyType
	case basetypes.KindVariable, basetypes.KindField, basetypes.KindConstant, basetypes.KindEnumMember:
		return NodeFamilyValue
	case basetypes.KindFile, basetypes.KindPackage:
		return NodeFamilyContainer
	case basetypes.KindModule:
		return NodeFamilyModule
	default:
		return NodeFamilyUnknown
	}
}

// CompareKinds compares two node kinds, using a family only when exact kinds differ.
func CompareKinds(candidate, target basetypes.NodeKind) MatchLevel {
	if candidate == "" || target == "" {
		return MatchUnknown
	}
	if candidate == target {
		return MatchExact
	}
	candidateFamily := NodeFamilyOf(candidate)
	if candidateFamily != NodeFamilyUnknown && candidateFamily == NodeFamilyOf(target) {
		return MatchFamily
	}
	return MatchConflict
}

// CompareModuleClasses compares two module classes when both values are known.
func CompareModuleClasses(candidate, target basetypes.ModuleClass) MatchLevel {
	if candidate == basetypes.ModuleUnknown || target == basetypes.ModuleUnknown {
		return MatchUnknown
	}
	if candidate == target {
		return MatchExact
	}
	return MatchConflict
}
