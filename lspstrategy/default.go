package lspstrategy

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// DefaultStrategy 是全局默认策略，实现当前硬编码的通用逻辑。
// 匹配 provider="" 且 language=""，作为 Resolve 的最终兜底策略。
type DefaultStrategy struct{}

// Name 返回策略名称。
func (s *DefaultStrategy) Name() string { return "default" }

// Match 只在 provider 和 language 均为空时匹配（全局兜底）。
func (s *DefaultStrategy) Match(providerName, language string) bool {
	return providerName == "" && language == ""
}

// ClassifyReference 实现默认的引用分类逻辑，与当前 enrich_edges.go 中
// classifyReferenceTarget 的行为完全一致。
func (s *DefaultStrategy) ClassifyReference(ctx ReferenceContext) basetypes.EdgeKind {
	if ctx.TargetNode == nil {
		return ""
	}
	// 导入节点：跳过，不生成引用边
	if ctx.TargetNode.Kind == basetypes.KindImport {
		return ""
	}
	// 局部变量：统一归为 reads
	if ctx.TargetNode.Kind == basetypes.KindLocal {
		return basetypes.EdgeReads
	}
	// 方法引用接收者类型：member_of
	if ctx.FromNode != nil &&
		ctx.FromNode.Kind == basetypes.KindMethod &&
		(ctx.TargetNode.Kind == basetypes.KindType || ctx.TargetNode.Kind == basetypes.KindInterface) &&
		(strings.HasPrefix(ctx.FromNode.ID, string(ctx.TargetNode.ID)+".") || strings.HasPrefix(ctx.FromNode.ID, string(ctx.TargetNode.ID)+"#")) {
		return basetypes.EdgeMemberOf
	}
	// 默认：通用符号引用
	return basetypes.EdgeReferences
}

// ClassifyTypeRelation 决定类型层级关系的边类型。
// 默认逻辑：如果从非接口节点指向接口节点，则为 EdgeImplements，否则为 EdgeExtends。
func (s *DefaultStrategy) ClassifyTypeRelation(ctx TypeRelationContext) basetypes.EdgeKind {
	if ctx.FromNode != nil && ctx.ToNode != nil &&
		ctx.FromNode.Kind != basetypes.KindInterface && ctx.ToNode.Kind == basetypes.KindInterface {
		return basetypes.EdgeImplements
	}
	return basetypes.EdgeExtends
}

// BuildClaimSpec 构建带有 ExpectedKinds hint 的认领参数。
// 根据目标节点类型设置 ExpectedKinds，提高 stub 认领的精确度。
func (s *DefaultStrategy) BuildClaimSpec(ctx ClaimContext) enrich.ClaimSpec {
	spec := enrich.ClaimSpec{
		FromID: ctx.FromNode.ID,
		Kind:   ctx.Kind,
		Line:   ctx.Line,
	}
	if ctx.ToNode != nil {
		spec.NewTargetID = ctx.ToNode.ID
		spec.ExpectedKinds = []basetypes.NodeKind{ctx.ToNode.Kind}
	}
	return spec
}

// ShouldPromoteReference 返回 false：默认策略不将 references 提升为 calls。
func (s *DefaultStrategy) ShouldPromoteReference(_ ReferenceContext) bool {
	return false
}

// init 注册默认策略，确保 Resolve 始终有兜底。
func init() {
	Register(&DefaultStrategy{})
}
