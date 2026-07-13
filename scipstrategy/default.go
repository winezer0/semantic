package scipstrategy

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/scipclient"
)

// DefaultStrategy 是全局默认 SCIP 策略，实现当前硬编码的通用逻辑。
type DefaultStrategy struct{}

func (s *DefaultStrategy) Name() string { return "default" }

func (s *DefaultStrategy) Match(_, _ string) bool { return true }

// InferEdgeKind 根据 SCIP SymbolRoles 优先推断，回退到基于符号后缀的启发式推断。
func (s *DefaultStrategy) InferEdgeKind(symbol string, roles int32, targetNodeKind basetypes.NodeKind) basetypes.EdgeKind {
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
	// ponytail: 函数调用后缀回退
	if strings.HasSuffix(symbol, "().") {
		return basetypes.EdgeCalls
	}
	return ""
}

// ExpectedDefinitionKinds 根据 SCIP 符号文本推断定义节点可能的类型。
func (s *DefaultStrategy) ExpectedDefinitionKinds(symbol string) []basetypes.NodeKind {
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

// ExtractSymbolName 从 SCIP 完整符号标识中提取简短符号名。
func (s *DefaultStrategy) ExtractSymbolName(symbol string) string {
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
	Register(&DefaultStrategy{})
}
