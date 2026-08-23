package lspstrategy

import (
	"sync"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// ReferenceContext provides context for reference classification.
type ReferenceContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	TargetNode   *basetypes.Node
	RefPath      string
	RefLine      int
}

// ClaimContext provides context for building claim parameters.
type ClaimContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	ToNode       *basetypes.Node
	Kind         basetypes.EdgeKind
	Line         int
}

// TypeRelationContext provides context for type hierarchy classification (extends/implements).
type TypeRelationContext struct {
	ProviderName string
	Language     string
	FromNode     *basetypes.Node
	ToNode       *basetypes.Node
}

// SemanticStrategy defines the strategy interface for interpreting LSP results per Provider + Language.
type SemanticStrategy interface {
	// Name returns the strategy name for logging and debugging.
	Name() string
	// Match reports whether this strategy applies to the given provider and language.
	Match(providerName string, language string) bool

	// ClassifyReference decides what edge type an LSP reference result should be interpreted as.
	ClassifyReference(ctx ReferenceContext) basetypes.EdgeKind
	// ClassifyTypeRelation decides the edge type for type hierarchy (extends/implements).
	ClassifyTypeRelation(ctx TypeRelationContext) basetypes.EdgeKind
	// BuildClaimSpec builds claim parameters with provider/language-specific hints.
	BuildClaimSpec(ctx ClaimContext) enrich.ClaimSpec
	// ShouldPromoteReference returns whether references should be promoted to calls.
	ShouldPromoteReference(ctx ReferenceContext) bool
}

// Global strategy registry.
var (
	strategiesMu sync.RWMutex
	strategies   []SemanticStrategy
)

// Register registers a strategy in the global registry.
func Register(s SemanticStrategy) {
	strategiesMu.Lock()
	defer strategiesMu.Unlock()
	strategies = append(strategies, s)
}

// Resolve finds the best matching strategy by priority:
//  1. provider + language exact match
//  2. provider default (language="")
//  3. language default (provider="")
//  4. global default (provider="", language="")
//
// Returns nil if no match is found.
func Resolve(providerName, language string) SemanticStrategy {
	strategiesMu.RLock()
	registered := append([]SemanticStrategy(nil), strategies...)
	strategiesMu.RUnlock()
	for _, s := range registered {
		if s.Match(providerName, language) {
			return s
		}
	}
	for _, s := range registered {
		if s.Match(providerName, "") {
			return s
		}
	}
	for _, s := range registered {
		if s.Match("", language) {
			return s
		}
	}
	for _, s := range registered {
		if s.Match("", "") {
			return s
		}
	}
	return nil
}
