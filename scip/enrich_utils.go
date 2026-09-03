package scip

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/langmeta/declare"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/pathmatch"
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
			if declare.IsTypeDeclLine(line) {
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
		score, err := scoreSCIPEdgeCandidate(ctx, g, edge, toID, line)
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
func scoreSCIPEdgeCandidate(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge, toID string, line int) (int, error) {
	if edge == nil {
		return 0, nil
	}
	edgeInfo, err := nodeInfoFromID(ctx, g, edge.To, edge.TargetModuleClass)
	if err != nil {
		return 0, err
	}
	toInfo, err := nodeInfoFromID(ctx, g, toID, basetypes.ModuleUnknown)
	if err != nil {
		return 0, err
	}
	targetKind := toInfo.Kind
	if targetKind == basetypes.KindFunction || targetKind == basetypes.KindMethod {
		if !isCallableKind(edgeInfo.Kind) && !isUnresolvedNodeID(edgeInfo.ID) {
			return 0, nil
		}
	}
	score := 0
	if edgeInfo.ID == toInfo.ID {
		score += 100
	}
	if line > 0 && edge.Line > 0 {
		if edge.Line != line {
			return 0, nil
		}
		score += 50
	}
	nameScore, nameOK := scoreSCIPEdgeSymbolName(edgeInfo, toInfo)
	if !nameOK {
		return 0, nil
	}
	score += nameScore
	if !edgeInfo.Resolved && isUnresolvedNodeID(edgeInfo.ID) {
		score += 15
	}
	kindMatch := pathmatch.CompareKinds(edgeInfo.Kind, toInfo.Kind)
	if kindMatch == pathmatch.MatchExact {
		score += 20
	} else if kindMatch == pathmatch.MatchFamily {
		score += 10
	}
	if pathmatch.CompareModuleClasses(edgeInfo.ModuleClass, toInfo.ModuleClass) == pathmatch.MatchExact {
		score += 12
	}
	if edgeInfo.Owner != "" && toInfo.Owner != "" && edgeInfo.Owner == toInfo.Owner {
		score += 8
	}
	edgeModule := edgeInfo.ModuleHint()
	toModule := toInfo.ModuleHint()
	if edgeModule != "" && toModule != "" && edgeModule == toModule {
		score += 8
	}
	return score, nil
}

// scoreSCIPEdgeSymbolName prefers strict symbol identity and permits a guarded
// low-confidence fallback for unresolved import stubs. The fallback is kept
// here because it is specific to SCIP candidate claiming.
func scoreSCIPEdgeSymbolName(candidate, target pathmatch.NodeInfo) (int, bool) {
	candidateName := candidate.SymbolName()
	targetName := target.SymbolName()
	if candidateName != "" && targetName != "" {
		if strings.EqualFold(candidateName, targetName) {
			return 40, true
		}
		return 0, false
	}
	if !scipImportStubNameAvailable(candidate) && !scipImportStubNameAvailable(target) {
		return 0, false
	}
	if candidate.Module == "" || target.Module == "" {
		return 0, false
	}
	if pathmatch.CompareModules(candidate.Module, target.Module) != pathmatch.MatchExact {
		return 0, false
	}
	if pathmatch.CompareModuleClasses(candidate.ModuleClass, target.ModuleClass) == pathmatch.MatchConflict {
		return 0, false
	}
	if !strings.EqualFold(candidate.TrailingName(), target.TrailingName()) {
		return 0, false
	}
	return 5, true
}

func scipImportStubNameAvailable(info pathmatch.NodeInfo) bool {
	return !info.Resolved && info.Name == "" && info.QualifiedName == "" && info.Module != ""
}

// nodeInfoFromID combines unified ID fields with authoritative graph metadata when available.
func nodeInfoFromID(ctx context.Context, g memstore.ContextStore, nodeID string, moduleClass basetypes.ModuleClass) (pathmatch.NodeInfo, error) {
	info := pathmatch.NodeInfoFromID(nodeID, moduleClass)
	if g != nil {
		if node, err := g.GetNodeContext(ctx, nodeID); err != nil {
			return pathmatch.NodeInfo{}, err
		} else if node != nil {
			info = pathmatch.MergeNodeInfo(info, pathmatch.NodeInfoFromNode(node))
		}
	}
	return info, nil
}

// isCallableKind checks whether the target node is a callable entity.
func isCallableKind(kind basetypes.NodeKind) bool {
	return kind == basetypes.KindFunction || kind == basetypes.KindMethod
}

// isUnresolvedNodeID checks whether the node ID is still in unresolved form.
func isUnresolvedNodeID(nodeID string) bool {
	return basetypes.IsUnresolvedTarget(nodeID)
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
		"go.mod",
		"Cargo.toml",
		"package.json",
		"pyproject.toml",
		"pom.xml",
		"build.gradle",
		"build.gradle.kts",
		"Gemfile",
		"mix.exs",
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
