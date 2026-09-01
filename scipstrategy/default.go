package scipstrategy

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/scipclient"
)

// DefaultStrategy is the global default SCIP strategy, implementing the current hardcoded general logic.
type DefaultStrategy struct{}

func (s *DefaultStrategy) Name() string           { return "default" }
func (s *DefaultStrategy) Match(_, _ string) bool { return true }

// InferEdgeKind prefers inference from SCIP SymbolRoles, falling back to symbol suffix heuristics.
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
		if basetypes.IsValueLikeNodeKind(targetNodeKind) {
			return basetypes.EdgeReads
		}
		return basetypes.EdgeReferences
	}
	// ponytail: function call suffix fallback
	if strings.HasSuffix(symbol, "().") {
		return basetypes.EdgeCalls
	}
	return ""
}

// ExpectedDefinitionKinds infers possible node kinds for a definition from the SCIP symbol text.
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

// ExtractSymbolName extracts a short symbol name from the full SCIP symbol identifier.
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
