package lspstrategy

import (
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// ReferenceContext 为引用分类提供上下文。
type ReferenceContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	TargetNode   *basetypes.Node
	RefPath      string
	RefLine      int
}

// ClaimContext 为构建认领参数提供上下文。
type ClaimContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	ToNode       *basetypes.Node
	Kind         basetypes.EdgeKind
	Line         int
}

// TypeRelationContext 为类型层级分类（extends/implements）提供上下文。
type TypeRelationContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	ToNode       *basetypes.Node
}

// SemanticStrategy 定义按 Provider + Language 解释 LSP 结果的策略接口。
type SemanticStrategy interface {
	// Name 返回策略名称，用于日志和调试。
	Name() string
	// Match 判断该策略是否适用于指定的 Provider 和语言。
	Match(providerName string, language string) bool

	// ClassifyReference 决定一条 LSP reference 结果应解释成什么边类型。
	ClassifyReference(ctx ReferenceContext) basetypes.EdgeKind
	// ClassifyTypeRelation 决定类型层级关系（extends/implements）的边类型。
	ClassifyTypeRelation(ctx TypeRelationContext) basetypes.EdgeKind
	// BuildClaimSpec 构建带有 Provider/语言特定 hint 的认领参数。
	BuildClaimSpec(ctx ClaimContext) enrich.ClaimSpec
	// ShouldPromoteReference 返回是否应将 references 提升为 calls。
	ShouldPromoteReference(ctx ReferenceContext) bool
}

// 全局策略注册表。
var strategies []SemanticStrategy

// Register 注册一个策略到全局注册表。
func Register(s SemanticStrategy) {
	strategies = append(strategies, s)
}

// Resolve 按优先级查找最匹配的策略：
//  1. provider + language 精确匹配
//  2. provider 默认（language=""）
//  3. language 默认（provider=""）
//  4. 全局默认（provider="", language=""）
//
// 无匹配时返回 nil。
func Resolve(providerName, language string) SemanticStrategy {
	for _, s := range strategies {
		if s.Match(providerName, language) {
			return s
		}
	}
	for _, s := range strategies {
		if s.Match(providerName, "") {
			return s
		}
	}
	for _, s := range strategies {
		if s.Match("", language) {
			return s
		}
	}
	for _, s := range strategies {
		if s.Match("", "") {
			return s
		}
	}
	return nil
}
