// Package pathmatch provides pure helpers for matching graph node paths with candidates.
package pathmatch

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
)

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
	ID            string
	Kind          basetypes.NodeKind
	ModuleClass   basetypes.ModuleClass
	Name          string
	QualifiedName string
	Owner         string
	Module        string
	FilePath      string
	Resolved      bool
}

// SymbolName returns the explicit symbol name, then the qualified-name suffix,
// with a legacy ID fallback. It never derives a symbol name from the module.
func (info NodeInfo) SymbolName() string {
	if info.Name != "" {
		return info.Name
	}
	if info.QualifiedName != "" {
		return trailingSegment(info.QualifiedName)
	}
	if strings.HasPrefix(info.ID, basetypes.ResolvedNodePrefix) || strings.HasPrefix(info.ID, basetypes.UnresolvedNodePrefix) {
		return ""
	}
	if _, err := basetypes.ParseNativeID(info.ID); err == nil {
		return ""
	}
	if index := strings.LastIndex(info.ID, "::"); index >= 0 {
		return trailingSegment(info.ID[index+2:])
	}
	return trailingSegment(info.ID)
}

func trailingSegment(value string) string {
	if index := strings.LastIndexAny(value, "./"); index >= 0 {
		return value[index+1:]
	}
	return value
}

// TrailingName returns the name used by legacy import-based and qualified stubs.
// Module names take precedence over qualified names to preserve that format's semantics.
func (info NodeInfo) TrailingName() string {
	if info.Name != "" {
		return info.Name
	}
	if info.Module != "" {
		return trailingSegment(info.Module)
	}
	if info.QualifiedName != "" {
		return trailingSegment(info.QualifiedName)
	}
	return info.SymbolName()
}

// ModuleHint returns the module identity used for external and module nodes.
func (info NodeInfo) ModuleHint() string {
	if info.Module == "" {
		return ""
	}
	if basetypes.IsExternalModuleClass(info.ModuleClass) {
		if name := info.SymbolName(); name != "" {
			return info.Module + "::" + name
		}
		return info.Module
	}
	if info.Kind == basetypes.KindModule {
		return info.Module
	}
	return ""
}

// NodeInfoFromID extracts matchable identity fields from a unified node ID.
func NodeInfoFromID(nodeID string, moduleClass basetypes.ModuleClass) NodeInfo {
	return nodeInfoFromTarget(nodeID, basetypes.ToNodeFromID(nodeID), moduleClass)
}

// NodeInfoFromEdgeTarget describes a virtual endpoint even if its ID is opaque.
func NodeInfoFromEdgeTarget(edge *basetypes.Edge) NodeInfo {
	if edge == nil {
		return NodeInfo{}
	}
	return nodeInfoFromTarget(edge.To, edge.TargetIdentity(), edge.TargetModuleClass)
}

func nodeInfoFromTarget(id string, tn basetypes.ToNode, moduleClass basetypes.ModuleClass) NodeInfo {
	return NodeInfo{
		ID:            id,
		Kind:          tn.NodeKind,
		ModuleClass:   moduleClass,
		Name:          tn.Name,
		QualifiedName: tn.QualName,
		Owner:         tn.TypeName,
		Module:        tn.PkgName,
		FilePath:      tn.FilePath,
		Resolved:      tn.IsResolved,
	}
}

// NodeInfoFromNode converts graph node metadata into matching identity fields.
func NodeInfoFromNode(node *basetypes.Node) NodeInfo {
	if node == nil {
		return NodeInfo{}
	}
	return NodeInfo{
		ID:            node.ID,
		Kind:          node.Kind,
		ModuleClass:   node.ModuleClass,
		Name:          node.Name,
		QualifiedName: node.QualName,
		Owner:         node.TypeName,
		Module:        node.PkgName,
		FilePath:      node.FilePath,
		Resolved:      node.ID != "" && !basetypes.IsUnresolvedTarget(node.ID),
	}
}

// MergeNodeInfo overlays reliable graph metadata on parsed ID metadata.
// Empty overlay fields do not erase values recovered from the ID.
func MergeNodeInfo(base, overlay NodeInfo) NodeInfo {
	if overlay.ID != "" {
		base.ID = overlay.ID
		base.Resolved = base.Resolved || overlay.Resolved
	}
	if overlay.Kind != "" {
		base.Kind = overlay.Kind
	}
	if overlay.ModuleClass != basetypes.ModuleUnknown {
		base.ModuleClass = overlay.ModuleClass
	}
	if overlay.Name != "" {
		base.Name = overlay.Name
	}
	if overlay.QualifiedName != "" {
		base.QualifiedName = overlay.QualifiedName
	}
	if overlay.Owner != "" {
		base.Owner = overlay.Owner
	}
	if overlay.Module != "" {
		base.Module = overlay.Module
	}
	if overlay.FilePath != "" {
		base.FilePath = overlay.FilePath
	}
	return base
}

// SameName reports whether both nodes have the same explicit symbol name.
func SameName(candidate, target NodeInfo) bool {
	return candidate.Name != "" && candidate.Name == target.Name
}

// SameSymbolLocation compares explicit symbol names and file paths.
// When allowMissingFile is true, an empty file path is treated as unknown.
func SameSymbolLocation(candidate, target NodeInfo, allowMissingFile bool) bool {
	if !SameName(candidate, target) {
		return false
	}
	return candidate.FilePath == target.FilePath ||
		(allowMissingFile && (candidate.FilePath == "" || target.FilePath == ""))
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

// CompareModules compares two module identifiers when both values are known.
func CompareModules(candidate, target string) MatchLevel {
	if candidate == "" || target == "" {
		return MatchUnknown
	}
	if candidate == target {
		return MatchExact
	}
	return MatchConflict
}
