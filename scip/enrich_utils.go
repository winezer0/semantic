package scip

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/langmeta/decl"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/scipclient"
)

// extractSymbolName extracts a short symbol name from a full SCIP symbol identifier string.
// Supports SCIP URI formats for all languages: scip-go, scip-python, scip-typescript, etc.
func extractSymbolName(symbol string) string {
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

// extractTypeFromDocs extracts type signature information from SCIP symbol documentation text.
// Supports multi-language declaration prefixes: Go (func/type/var/const), Python (def/class),
// TypeScript (function/const/let/class/interface), Java/C# (public/private/protected).
func extractTypeFromDocs(docs []string) string {
	for _, doc := range docs {
		lines := strings.SplitN(doc, "\n", 2)
		if len(lines) > 0 {
			line := strings.TrimSpace(lines[0])
			if decl.IsTypeDeclLine(line) {
				return line
			}
			if !strings.Contains(line, " ") && len(line) > 0 && len(line) < 100 {
				return line
			}
		}
	}
	return ""
}

// findContainingNode finds the code node with the smallest scope (innermost) in the current file that contains the given line number.
func findContainingNode(ctx context.Context, g memstore.ContextStore, filePath string, line int) (*basetypes.Node, error) {
	nodes, err := g.GetFileNodesContext(ctx, filePath)
	if err != nil {
		return nil, fmt.Errorf("read file nodes: %w", err)
	}
	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		if n.StartLine <= line && line <= n.EndLine {
			size := n.EndLine - n.StartLine
			if size < bestSize {
				best = n
				bestSize = size
			}
		}
	}
	return best, nil
}

// inferEdgeKind infers the semantic edge type based on the types of the source reference node and the target definition node.
func inferEdgeKind(from, to *basetypes.Node) basetypes.EdgeKind {
	if to == nil {
		return ""
	}
	switch to.Kind {
	case basetypes.KindFunction, basetypes.KindMethod:
		return basetypes.EdgeCalls
	case basetypes.KindType, basetypes.KindInterface:
		// Target kind alone cannot distinguish a declaration binding from a type use;
		// keep the fallback relation and let the source context refine it.
		return basetypes.EdgeReferences
	case basetypes.KindVariable, basetypes.KindField, basetypes.KindConstant,
		basetypes.KindEnumMember, basetypes.KindParam, basetypes.KindLocal:
		return basetypes.EdgeReads
	default:
		return basetypes.EdgeReferences
	}
}

// inferEdgeKindFromRoles infers the edge type from SCIP SymbolRoles and the target node type.
// Prefers precise role information from SymbolRoles, falling back to node-type-based inference.
func inferEdgeKindFromRoles(from, to *basetypes.Node, symbolRoles int32) basetypes.EdgeKind {
	if to == nil {
		return ""
	}
	if symbolRoles&scipclient.SymbolRole_Call != 0 {
		return basetypes.EdgeCalls
	}
	if symbolRoles&scipclient.SymbolRole_Declaration != 0 {
		switch to.Kind {
		case basetypes.KindFunction, basetypes.KindMethod:
			return basetypes.EdgeCalls
		}
	}
	if symbolRoles&scipclient.SymbolRole_Type != 0 {
		// SCIP's type role identifies the target category, not whether this is typed_as.
		return basetypes.EdgeReferences
	}
	if symbolRoles&scipclient.SymbolRole_Implementation != 0 {
		return basetypes.EdgeImplements
	}
	if symbolRoles&scipclient.SymbolRole_Parameter != 0 {
		return basetypes.EdgeParamOf
	}
	if symbolRoles&scipclient.SymbolRole_Receiver != 0 {
		return basetypes.EdgeMemberOf
	}
	if symbolRoles&scipclient.SymbolRole_Reference != 0 {
		if basetypes.IsValueLikeNodeKind(to.Kind) {
			return basetypes.EdgeReads
		}
		return basetypes.EdgeReferences
	}
	return inferEdgeKind(from, to)
}

// expectedDefinitionKinds infers the possible definition node types from SCIP symbol text,
// used during phase 1 symbol-to-node mapping to prevent resolving functions/methods to parameter or local variable nodes.
func expectedDefinitionKinds(symbol string) []basetypes.NodeKind {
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

// matchNodeByNameAndKinds matches a node in the given file by short symbol name and candidate types.
func matchNodeByNameAndKinds(ctx context.Context, g memstore.ContextStore, name, filePath string, kinds []basetypes.NodeKind) (*basetypes.Node, error) {
	nodes, err := g.GetFileNodesContext(ctx, filePath)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if n.Name != name {
			continue
		}
		if !enrich.IsExpectedKind(n.Kind, kinds) {
			continue
		}
		return n, nil
	}
	return nil, nil
}

// claimSCIPEdge preferentially claims edges pre-generated by parser/resolver to avoid SCIP adding duplicates.
// First matches by exact kind, then by any same-target edge on the same line; once matched, upgrades to EXTRACTED.
func claimSCIPEdge(ctx context.Context, g memstore.ContextStore, fromID, toID string, line int, provider string) (*basetypes.Edge, error) {
	if existing, err := claimSCIPEdgeByKinds(ctx, g, fromID, toID, line, provider, []basetypes.EdgeKind{
		basetypes.EdgeCalls,
		basetypes.EdgeInstantiates,
		basetypes.EdgeReferences,
		basetypes.EdgeReads,
		basetypes.EdgeWrites,
		basetypes.EdgeTypedAs,
		basetypes.EdgeReturns,
		basetypes.EdgeComposes,
		basetypes.EdgeExtends,
		basetypes.EdgeImplements,
		basetypes.EdgeParamOf,
		basetypes.EdgeMemberOf,
	}); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	return nil, nil
}

// claimSCIPEdgeByKinds claims edges by a candidate edge type set.
// Uses a "collect candidates + score + unique top-score confirmation" strategy:
// 1. Exact match returns directly;
// 2. Other candidates are scored by line number, target name, edge type, and node category;
// 3. Only confirms when there is a unique top-score candidate; otherwise returns nil for the caller to add a new edge.
func claimSCIPEdgeByKinds(ctx context.Context, g memstore.ContextStore, fromID, toID string, line int, provider string, kinds []basetypes.EdgeKind) (*basetypes.Edge, error) {
	resolvedSymbol := extractNodeIDSymbol(toID)
	targetKind, err := nodeKindFromID(ctx, g, toID)
	if err != nil {
		return nil, err
	}
	var best *basetypes.Edge
	bestScore := 0
	bestCount := 0
	edges, err := g.GetOutEdgesContext(ctx, fromID)
	if err != nil {
		return nil, err
	}
	for _, edge := range edges {
		if len(kinds) > 0 && !edgeKindAllowed(edge.Kind, kinds) {
			continue
		}
		score, err := scoreSCIPEdgeCandidate(ctx, g, edge, toID, line, resolvedSymbol, targetKind)
		if err != nil {
			return nil, err
		}
		if score == 0 {
			continue
		}
		if score > bestScore {
			best = edge
			bestScore = score
			bestCount = 1
			continue
		}
		if score == bestScore {
			bestCount++
		}
	}
	if best == nil || bestScore == 0 || bestCount != 1 {
		return nil, nil
	}
	oldKey := basetypes.EdgeKeyOf(best)
	best.To = toID
	if oldKey.To != toID {
		if err := g.ReindexEdgeByKeyContext(ctx, oldKey, best); err != nil {
			return nil, err
		}
	}
	enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, best, provider, basetypes.OriginLSPResolved)
	return best, nil
}

// scoreSCIPEdgeCandidate scores a claim candidate edge.
// Higher scores indicate a greater likelihood that this edge corresponds to the parser pre-generated edge for the current SCIP relationship.
func scoreSCIPEdgeCandidate(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, toID string, line int, resolvedSymbol string, targetKind basetypes.NodeKind) (int, error) {
	if edge == nil {
		return 0, nil
	}
	if targetKind == basetypes.KindFunction || targetKind == basetypes.KindMethod {
		edgeTargetKind, err := nodeKindFromID(ctx, g, edge.To)
		if err != nil {
			return 0, err
		}
		if !isCallableKind(edgeTargetKind) && !isUnresolvedNodeID(edge.To) {
			return 0, nil
		}
	}
	score := 0
	if edge.To == toID {
		score += 100
	}
	if line > 0 && edge.Line > 0 {
		if edge.Line != line {
			return 0, nil
		}
		score += 50
	}
	existingSymbol := extractNodeIDSymbol(edge.To)
	if existingSymbol == "" || resolvedSymbol == "" {
		return 0, nil
	}
	if !strings.EqualFold(existingSymbol, resolvedSymbol) {
		return 0, nil
	}
	score += 40
	if isUnresolvedNodeID(edge.To) {
		score += 15
	}
	edgeClass := classifyNodeID(edge.To, edge.TargetModuleClass)
	toClass := classifyNodeID(toID, basetypes.ModuleUnknown)
	if edgeClass != "unknown" && toClass != "unknown" && edgeClass == toClass {
		score += 10
	}
	edgeOwner := extractOwnerHint(edge.To)
	toOwner := extractOwnerHint(toID)
	if edgeOwner != "" && toOwner != "" && edgeOwner == toOwner {
		score += 8
	}
	edgeModule := extractModuleHint(edge.To, edge.TargetModuleClass)
	toModule := extractModuleHint(toID, basetypes.ModuleUnknown)
	if edgeModule != "" && toModule != "" && edgeModule == toModule {
		score += 8
	}
	return score, nil
}

// nodeKindFromID reads the node type from the graph by node ID; external and unresolved symbols are extracted via the unified format.
func nodeKindFromID(ctx context.Context, g memstore.ContextStore, nodeID string) (basetypes.NodeKind, error) {
	if g != nil {
		if node, err := g.GetNodeContext(ctx, nodeID); err != nil {
			return "", err
		} else if node != nil {
			return node.Kind, nil
		}
	}
	// Unified format: extract directly from the NodeKind field.
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	if tn.NodeKind != "" {
		return tn.NodeKind, nil
	}
	return "", nil
}

// isCallableKind checks whether the target node is a callable entity.
func isCallableKind(kind basetypes.NodeKind) bool {
	return kind == basetypes.KindFunction || kind == basetypes.KindMethod
}

// extractNodeIDSymbol extracts the symbol name from a node ID.
// Unified format is parsed via ParseUnifiedNodeID; non-unified format (e.g., main.go::Foo) extracts the last segment after ::.
func extractNodeIDSymbol(nodeID string) string {
	if tn := basetypes.ParseUnifiedNodeID(nodeID); tn.Name != "" {
		return tn.Name
	}
	if idx := strings.LastIndex(nodeID, "::"); idx >= 0 {
		return nodeID[idx+2:]
	}
	return nodeID
}

// isUnresolvedNodeID checks whether the node ID is still in unresolved form.
func isUnresolvedNodeID(nodeID string) bool {
	return basetypes.IsUnresolvedTarget(nodeID)
}

// classifyNodeID roughly classifies a node category based on the unified-format node ID, used for secondary filtering.
func classifyNodeID(nodeID string, moduleClass basetypes.ModuleClass) string {
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	switch tn.NodeKind {
	case basetypes.KindParam, basetypes.KindLocal:
		return "param"
	case basetypes.KindModule:
		return "module"
	case basetypes.KindFunction, basetypes.KindMethod, basetypes.KindType,
		basetypes.KindInterface, basetypes.KindField, basetypes.KindVariable,
		basetypes.KindConstant, basetypes.KindFile:
		return "symbol"
	}
	if basetypes.IsExternalModuleClass(moduleClass) {
		return "external"
	}
	return "unknown"
}

// extractOwnerHint extracts the owning entity name from a unified-format node ID, used for secondary filtering in method/member scenarios.
func extractOwnerHint(nodeID string) string {
	return basetypes.ParseUnifiedNodeID(nodeID).TypeName
}

// extractModuleHint extracts module hint information from a unified-format node ID for external symbols or module nodes.
func extractModuleHint(nodeID string, moduleClass basetypes.ModuleClass) string {
	tn := basetypes.ParseUnifiedNodeID(nodeID)
	if tn.PkgName != "" && basetypes.IsExternalModuleClass(moduleClass) {
		if tn.Name != "" {
			return tn.PkgName + "::" + tn.Name
		}
		return tn.PkgName
	}
	if tn.NodeKind == basetypes.KindModule && tn.PkgName != "" {
		return tn.PkgName
	}
	return ""
}

// confirmSCIPEdge upgrades an existing edge to SCIP-level high-confidence edge.
func confirmSCIPEdge(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, provider string) {
	enrich.ConfirmEdgeInStoreWithOrigin(ctx, g, edge, provider, basetypes.OriginLSPResolved)
}

// edgeKindAllowed checks whether an edge kind belongs to the candidate set.
func edgeKindAllowed(kind basetypes.EdgeKind, allowed []basetypes.EdgeKind) bool {
	for _, candidate := range allowed {
		if kind == candidate {
			return true
		}
	}
	return false
}

// computeSCIPPathPrefix finds the project root (via common config files),
// computes and returns the offset prefix of SCIP document paths relative to repoRoot.
func computeSCIPPathPrefix(repoRoot string) string {
	dir := repoRoot
	for {
		if hasProjectConfig(dir) {
			rel, err := filepath.Rel(dir, repoRoot)
			if err != nil {
				return ""
			}
			if rel == "." {
				return ""
			}
			return filepath.ToSlash(rel) + "/"
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// hasProjectConfig checks whether the directory contains any known project configuration file.
func hasProjectConfig(dir string) bool {
	for _, name := range []string{
		"go.mod", "Cargo.toml", "package.json",
		"pyproject.toml", "pom.xml",
		"build.gradle", "build.gradle.kts",
		"Gemfile", "mix.exs",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// normalizeSCIPPath normalizes the SCIP document path to the relative path used by graph nodes.
func normalizeSCIPPath(docPath, prefix string) string {
	path := docPath
	if prefix != "" {
		path = strings.TrimPrefix(path, prefix)
	}
	return filepath.ToSlash(path)
}
