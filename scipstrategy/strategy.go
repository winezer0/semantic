package scipstrategy

import (
	"github.com/winezer0/parser/basetypes"
)

// SCIPStrategy defines the strategy interface for interpreting SCIP results per indexer + language.
type SCIPStrategy interface {
	// Name returns the strategy name.
	Name() string
	// Match reports whether this strategy applies to the given indexer and language.
	Match(indexerName, language string) bool

	// InferEdgeKind infers the edge type from SCIP SymbolRoles and the target node kind.
	// symbol: the full SCIP symbol identifier; roles: bitwise-combined SymbolRoles mask; targetNodeKind: the target graph node kind.
	InferEdgeKind(symbol string, roles int32, targetNodeKind basetypes.NodeKind) basetypes.EdgeKind

	// ExpectedDefinitionKinds infers possible graph node kinds for a definition from the SCIP symbol text.
	ExpectedDefinitionKinds(symbol string) []basetypes.NodeKind

	// ExtractSymbolName extracts a short symbol name from the full SCIP symbol identifier.
	ExtractSymbolName(symbol string) string
}

// Global SCIP strategy registry.
var strategies []SCIPStrategy

// Register registers a SCIP strategy.
func Register(s SCIPStrategy) {
	strategies = append(strategies, s)
}

// Resolve finds the best matching SCIP strategy by priority:
//  1. indexer + language exact match
//  2. indexer default (language="")
//  3. language default (indexer="")
//  4. global default (indexer="", language="")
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
