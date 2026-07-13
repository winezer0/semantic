package scipstrategy

import (
	"github.com/winezer0/parser/basetypes"
)

// SCIPStrategy 定义按 SCIP 索引器 + 语言解释 SCIP 结果的策略接口。
type SCIPStrategy interface {
	// Name 返回策略名称。
	Name() string
	// Match 判断策略是否适用于指定的索引器和语言。
	Match(indexerName, language string) bool

	// InferEdgeKind 根据 SCIP SymbolRoles 和目标节点类型推断边类型。
	// symbol: SCIP 完整符号标识；roles: 按位组合的 SymbolRoles 位掩码；targetNodeKind: 目标图节点类型。
	InferEdgeKind(symbol string, roles int32, targetNodeKind basetypes.NodeKind) basetypes.EdgeKind

	// ExpectedDefinitionKinds 根据 SCIP 符号文本推断定义节点可能的图节点类型。
	ExpectedDefinitionKinds(symbol string) []basetypes.NodeKind

	// ExtractSymbolName 从 SCIP 完整符号标识中提取简短符号名。
	ExtractSymbolName(symbol string) string
}

// 全局 SCIP 策略注册表。
var strategies []SCIPStrategy

// Register 注册一个 SCIP 策略。
func Register(s SCIPStrategy) {
	strategies = append(strategies, s)
}

// Resolve 按优先级查找最匹配的 SCIP 策略：
//  1. indexer + language 精确匹配
//  2. indexer 默认（language=""）
//  3. language 默认（indexer=""）
//  4. 全局默认（indexer="", language=""）
func Resolve(indexerName, language string) SCIPStrategy {
	for _, s := range strategies {
		if s.Match(indexerName, language) {
			return s
		}
	}
	for _, s := range strategies {
		if s.Match(indexerName, "") {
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
