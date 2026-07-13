package scipstrategy

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/scipclient"
)

// GoStrategy scip-go 索引器特定策略。
// 在 DefaultStrategy 基础上补充：
// - 外部符号格式识别（scip-go gomod <module> <version> <package>/<symbol>）
// - 函数调用后缀推断（() 结尾符号 → EdgeCalls）
type GoStrategy struct{}

func (s *GoStrategy) Name() string { return "scip-go" }

func (s *GoStrategy) Match(indexerName, language string) bool {
	return indexerName == "scip-go" || language == "go"
}

// InferEdgeKind 优先按 SCIP roles 推断，回退到符号后缀启发式。
func (s *GoStrategy) InferEdgeKind(symbol string, roles int32, targetNodeKind basetypes.NodeKind) basetypes.EdgeKind {
	if roles&scipclient.SymbolRole_Call != 0 {
		return basetypes.EdgeCalls
	}
	if roles&scipclient.SymbolRole_Declaration != 0 {
		if targetNodeKind == basetypes.KindFunction || targetNodeKind == basetypes.KindMethod {
			return basetypes.EdgeCalls
		}
	}
	if roles&scipclient.SymbolRole_Type != 0 {
		return basetypes.EdgeReferences
	}
	if roles&scipclient.SymbolRole_Implementation != 0 {
		return basetypes.EdgeImplements
	}
	if roles&scipclient.SymbolRole_Parameter != 0 {
		return basetypes.EdgeParamOf
	}
	if roles&scipclient.SymbolRole_Receiver != 0 {
		return basetypes.EdgeMemberOf
	}
	if roles&scipclient.SymbolRole_Reference != 0 {
		return basetypes.EdgeReferences
	}
	// scip-go 以 () 结尾表示函数调用
	if strings.HasSuffix(symbol, "().") {
		return basetypes.EdgeCalls
	}
	return ""
}

// ExpectedDefinitionKinds 与 DefaultStrategy 相同。
func (s *GoStrategy) ExpectedDefinitionKinds(symbol string) []basetypes.NodeKind {
	trimmed := strings.TrimSpace(symbol)
	if trimmed == "" {
		return nil
	}
	if strings.HasSuffix(trimmed, "().") || strings.HasSuffix(trimmed, "()") {
		parts := strings.Fields(trimmed)
		last := parts[len(parts)-1]
		last = strings.TrimRight(last, ".")
		if strings.Count(last, ".") >= 1 {
			return []basetypes.NodeKind{basetypes.KindMethod, basetypes.KindFunction}
		}
		return []basetypes.NodeKind{basetypes.KindFunction, basetypes.KindMethod}
	}
	return []basetypes.NodeKind{basetypes.KindType, basetypes.KindInterface, basetypes.KindVariable, basetypes.KindConstant, basetypes.KindField}
}

// ExtractSymbolName 与 DefaultStrategy 相同。
func (s *GoStrategy) ExtractSymbolName(symbol string) string {
	parts := strings.Fields(symbol)
	if len(parts) == 0 {
		return ""
	}
	last := parts[len(parts)-1]
	last = strings.TrimRight(last, "().")
	if idx := strings.LastIndex(last, "/"); idx >= 0 {
		last = last[idx+1:]
	}
	if idx := strings.LastIndex(last, "."); idx >= 0 {
		last = last[idx+1:]
	}
	if idx := strings.LastIndex(last, "#"); idx >= 0 {
		last = last[idx+1:]
	}
	return last
}

func init() {
	Register(&GoStrategy{})
}
