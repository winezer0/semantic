package enrich

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/pathmatch"
)

// ReadTargetNodeInfo obtains the symbol identity from the materialized target.
func ReadTargetNodeInfo(ctx context.Context, g memstore.ContextStore, id string, moduleClass basetypes.ModuleClass) (pathmatch.NodeInfo, error) {
	info := pathmatch.NodeInfoFromID(id, moduleClass)
	if g == nil || id == "" {
		return info, nil
	}
	node, err := g.GetNodeContext(ctx, id)
	if err != nil {
		return pathmatch.NodeInfo{}, err
	}
	return pathmatch.MergeNodeInfo(info, pathmatch.NodeInfoFromNode(node)), nil
}

// ReadEdgeTargetInfo uses attached virtual target facts without looking for a node row.
func ReadEdgeTargetInfo(ctx context.Context, g memstore.ContextStore, edge *basetypes.Edge) (pathmatch.NodeInfo, error) {
	if edge == nil {
		return pathmatch.NodeInfo{}, nil
	}
	if err := edge.ValidateUnresolvedTarget(); err != nil {
		return pathmatch.NodeInfo{}, err
	}
	if edge.HasUnresolvedTarget() {
		return pathmatch.NodeInfoFromEdgeTarget(edge), nil
	}
	return ReadTargetNodeInfo(ctx, g, edge.To, edge.TargetModuleClass)
}

// MatchNodeByFileLine matches a Gortex code node by file path + line number.
// Core matching logic for SCIP and LSP semantic resolution results.
// Priority: find the innermost node (most precise symbol) that contains the line and has the smallest range.
func MatchNodeByFileLine(ctx context.Context, g memstore.ContextStore, filePath string, line int) (*basetypes.Node, error) {
	return MatchNodeByFileLineAndKinds(ctx, g, filePath, line, nil)
}

// MatchNodeByFileLineAndKinds matches a Gortex code node by file path, line number, and expected node kinds.
func MatchNodeByFileLineAndKinds(ctx context.Context, g memstore.ContextStore, filePath string, line int, expectedKinds []basetypes.NodeKind) (*basetypes.Node, error) {
	nodes, err := g.GetFileNodesContext(ctx, filePath)
	if err != nil {
		return nil, fmt.Errorf("read file nodes %q: %w", filePath, err)
	}

	var best *basetypes.Node
	bestSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile {
			continue
		}
		if !IsExpectedKind(n.Kind, expectedKinds) {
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
	if best != nil {
		return best, nil
	}

	bestDist := int(^uint(0) >> 1)
	bestFallbackSize := int(^uint(0) >> 1)
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile {
			continue
		}
		if !IsExpectedKind(n.Kind, expectedKinds) {
			continue
		}
		// Compute minimum distance to either StartLine or EndLine for accurate fallback matching
		dist := abs(n.StartLine - line)
		if d2 := abs(n.EndLine - line); d2 < dist {
			dist = d2
		}
		size := n.EndLine - n.StartLine
		if dist < bestDist || (dist == bestDist && size < bestFallbackSize) {
			best = n
			bestDist = dist
			bestFallbackSize = size
		}
	}
	if bestDist <= 2 {
		return best, nil
	}
	return nil, nil
}

// IsExpectedKind checks whether the node kind is in the expected kinds list.
// Returns true if the expected list is empty.
func IsExpectedKind(k basetypes.NodeKind, expectedKinds []basetypes.NodeKind) bool {
	if len(expectedKinds) == 0 {
		return true
	}
	for _, ek := range expectedKinds {
		if k == ek {
			return true
		}
	}
	return false
}

// MatchNodeByQualName matches a Gortex node by fully qualified name (pkg.class.function).
func MatchNodeByQualName(ctx context.Context, g memstore.ContextStore, qualName string) (*basetypes.Node, error) {
	return g.GetNodeByQualNameContext(ctx, qualName)
}

// MatchNodeByNameInFile matches a node by short name within a specific file.
func MatchNodeByNameInFile(ctx context.Context, g memstore.ContextStore, name, filePath string) (*basetypes.Node, error) {
	nodes, err := g.GetFileNodesContext(ctx, filePath)
	if err != nil {
		return nil, fmt.Errorf("read file nodes %q: %w", filePath, err)
	}
	for _, n := range nodes {
		if n.Name == name {
			return n, nil
		}
	}
	return nil, nil
}

// NormalizeFilePath converts an absolute path to a relative path from the repo root.
// Unifies storage format, eliminating cross-machine path differences.
func NormalizeFilePath(absPath, repoRoot string) string {
	rel, err := filepath.Rel(repoRoot, absPath)
	if err != nil {
		return absPath
	}
	return filepath.ToSlash(rel)
}

// ParseGortexID parses a Gortex node unique ID, splitting into file path and symbol name.
// ID format: "path/to/file.go::SymbolName", double colon as separator.
func ParseGortexID(id string) (filePath, symbolName string) {
	idx := strings.LastIndex(id, "::")
	if idx < 0 {
		// No separator: treat entire ID as file path, no symbol name.
		return id, ""
	}
	// First part: file path; second part: symbol name.
	return id[:idx], id[idx+2:]
}

// abs returns the absolute value of an integer.
func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
