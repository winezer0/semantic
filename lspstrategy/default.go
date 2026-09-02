package lspstrategy

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// DefaultStrategy is the global default strategy implementing the current hardcoded general logic.
// It matches provider="" and language="", serving as the final fallback for Resolve.
type DefaultStrategy struct{}

// Name returns the strategy name.
func (s *DefaultStrategy) Name() string { return "default" }

// Match only matches when both provider and language are empty (global fallback).
func (s *DefaultStrategy) Match(providerName, language string) bool {
	return providerName == "" && language == ""
}

// ClassifyReference implements the default reference classification logic, identical to the
// current classifyReferenceTarget behavior in enrich_edges.go.
func (s *DefaultStrategy) ClassifyReference(ctx ReferenceContext) basetypes.EdgeKind {
	if ctx.TargetNode == nil {
		return ""
	}
	// Import nodes: skip, no reference edge generated.
	if ctx.TargetNode.Kind == basetypes.KindImport {
		return ""
	}
	// Value-like symbols are read when LSP does not provide write-site information.
	if basetypes.IsValueLikeNodeKind(ctx.TargetNode.Kind) {
		return basetypes.EdgeReads
	}
	// Method referencing receiver type: member_of.
	if ctx.FromNode != nil &&
		ctx.FromNode.Kind == basetypes.KindMethod &&
		(ctx.TargetNode.Kind == basetypes.KindType || ctx.TargetNode.Kind == basetypes.KindInterface) &&
		(methodReceiverMatchesType(ctx.FromNode, ctx.TargetNode) ||
			strings.HasPrefix(ctx.FromNode.ID, string(ctx.TargetNode.ID)+".") || strings.HasPrefix(ctx.FromNode.ID, string(ctx.TargetNode.ID)+"#")) {
		return basetypes.EdgeMemberOf
	}
	// Default: general symbol reference.
	return basetypes.EdgeReferences
}

func methodReceiverMatchesType(method, receiver *basetypes.Node) bool {
	if method == nil || receiver == nil || method.TypeName == "" || receiver.Name == "" {
		return false
	}
	return method.TypeName == receiver.Name || strings.HasSuffix(method.TypeName, "."+receiver.Name)
}

// ClassifyTypeRelation decides the edge type for type hierarchy relationships.
// Default logic: if from a non-interface node to an interface node, it's EdgeImplements, otherwise EdgeExtends.
func (s *DefaultStrategy) ClassifyTypeRelation(ctx TypeRelationContext) basetypes.EdgeKind {
	if ctx.FromNode != nil && ctx.ToNode != nil &&
		ctx.FromNode.Kind != basetypes.KindInterface && ctx.ToNode.Kind == basetypes.KindInterface {
		return basetypes.EdgeImplements
	}
	return basetypes.EdgeExtends
}

// BuildClaimSpec builds claim parameters with ExpectedKinds hints.
// Sets ExpectedKinds based on the target node type to improve stub claim accuracy.
func (s *DefaultStrategy) BuildClaimSpec(ctx ClaimContext) enrich.ClaimSpec {
	spec := enrich.ClaimSpec{
		FromID: ctx.FromNode.ID,
		Kind:   ctx.Kind,
		Line:   ctx.Line,
	}
	if ctx.ToNode != nil {
		spec.NewTargetID = ctx.ToNode.ID
		spec.ExpectedKinds = []basetypes.NodeKind{ctx.ToNode.Kind}
		spec.TargetModuleClass = ctx.ToNode.ModuleClass
	}
	return spec
}

// ShouldPromoteReference returns false: the default strategy does not promote references to calls.
func (s *DefaultStrategy) ShouldPromoteReference(_ ReferenceContext) bool {
	return false
}

// init registers the default strategy, ensuring Resolve always has a fallback.
func init() {
	Register(&DefaultStrategy{})
}
