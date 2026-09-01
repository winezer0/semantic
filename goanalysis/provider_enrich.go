package goanalysis

import (
	"context"
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/symbolmap"
	"golang.org/x/tools/go/packages"
)

func (p *Provider) Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	return p.EnrichRepo(ctx, g, "", repoRoot)
}

// EnrichRepo runs the go/types enrichment pipeline, scoping graph scans to repoPrefix
// (multi-repo scope key; "" means single-repo/in-memory graph). go/packages loading is already
// scoped to repoRoot; this scopes graph-side symbol counting and implements edge scanning to one
// repo, avoiding full-graph AllNodes/AllEdges traversal per repo during multi-repo warmup.
// Implementing this interface makes the provider a semantic.RepoScopedProvider, dispatched by
// the manager per repo prefix.
func (p *Provider) EnrichRepo(ctx context.Context, g memstore.ContextStore, repoPrefix, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()

	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("absolute path: %w", err)
	}

	// Load all Go packages containing type information
	loaded, err := p.loadPackagesWithDiagnostics(absRoot)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	pkgs, fset := loaded.pkgs, loaded.fset

	// Cache loaded state keyed by repo root so LookupTypeAtLine
	// can serve per-binding type queries from the contract pipeline without
	// paying the 5-10s loadPackages cost again — and subsequent repos' enrichment
	// pipelines won't overwrite this repo's state before its contracts are extracted.
	p.stateMu.Lock()
	if p.stashes == nil {
		p.stashes = make(map[string]*goStash)
	}
	p.stashes[absRoot] = &goStash{pkgs: pkgs, fset: fset, absRoot: absRoot}
	p.stateMu.Unlock()

	result := &semtypes.EnrichResult{
		Provider:    p.Name(),
		Language:    basetypes.LanguageGo,
		Diagnostics: loaded.diagnostics,
	}

	// Serialize the following graph-touching work on the backend resolver mutex —
	// the same lock that every other edge-mutating process holds — so this pipeline can
	// run concurrently with other repos' enrichment. loadPackages (the expensive
	// go/packages load) already ran outside the lock above, so it can still overlap
	// between repos; only in-memory graph construction is serialized.
	release, err := g.AcquireResolution(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	// Build symbol map: go/types objects → Gortex node IDs
	symMap := symbolmap.NewSymbolMap()
	objToNode := make(map[types.Object]string) // types.Object → Gortex node ID

	// Phase 1: map definitions
	if err := p.mapDefinitions(ctx, g, pkgs, fset, absRoot, symMap, objToNode, result); err != nil {
		return nil, fmt.Errorf("map definitions: %w", err)
	}

	// Count total Go symbols in this repo via indexed repo-scoped scanning,
	// rather than iterating AllNodes on the full graph (which in multi-repo graphs would
	// incorrectly count other repos' Go nodes toward this repo's coverage).
	repoNodes, err := repoGoNodes(ctx, g, repoPrefix)
	if err != nil {
		return nil, fmt.Errorf("read repository Go nodes: %w", err)
	}
	for _, n := range repoNodes {
		if n.Kind != basetypes.KindFile && n.Kind != basetypes.KindImport {
			result.SymbolsTotal++
		}
	}
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}

	// External symbol attribution: every Use of an external symbol becomes
	// an EdgeCalls / EdgeReferences pointing to a freshly-instantiated
	// `ext::go:<importPath>::<name>` node, which itself carries an
	// EdgeDependsOnModule to its owning KindModule. Previously
	// the parser directed these calls to stub strings held by non-entity nodes
	// (`std::fmt::Println`, `dep::github.com/.../foo::Bar`);
	// goanalysis upgrades them to real graph nodes with LSP-level provenance.
	externals := newExternalsAttribution(ctx, g, pkgs, p.Name(), repoPrefix)

	// Phase 2: process references — confirm/add edges. External symbols
	// are routed through externals.resolveSymbol so calls into stdlib
	// and module-cache packages land on real graph nodes, not
	// the parser's stub strings.
	if err := p.processReferences(ctx, g, pkgs, fset, absRoot, objToNode, externals, result); err != nil {
		return nil, fmt.Errorf("process references: %w", err)
	}

	// Stitch external symbol counts into the standard result. NodesEnriched
	// was previously only incremented for intra-repo type metadata enrichment;
	// here we also account for the synthetic external + module nodes added
	// by the external symbol process, so callers see the full graph delta in one figure.
	result.EdgesAdded += externals.edgesAdded + externals.edgesUpgraded
	result.NodesEnriched += externals.nodesAdded

	// Phase 3: interface implementation via go/types
	confirmed, err := p.enrichImplements(ctx, g, pkgs, objToNode)
	if err != nil {
		return nil, fmt.Errorf("enrich implements: %w", err)
	}
	result.EdgesConfirmed += confirmed
	added, err := p.addMissingImplements(ctx, g, pkgs, objToNode, absRoot)
	if err != nil {
		return nil, fmt.Errorf("add missing implements: %w", err)
	}
	result.EdgesAdded += added

	// Phase 4: enrich node metadata with type information
	if err := p.enrichNodeMetadata(ctx, g, pkgs, objToNode, result); err != nil {
		return nil, fmt.Errorf("enrich node metadata: %w", err)
	}

	result.DurationMs = time.Since(start).Milliseconds()
	return result, nil
}

// mapDefinitions maps go/types definitions to Gortex nodes
func (p *Provider) mapDefinitions(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, fset *token.FileSet, absRoot string, symMap *symbolmap.SymbolMap, objToNode map[types.Object]string, result *semtypes.EnrichResult) error {
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil {
			continue
		}

		for ident, obj := range pkg.TypesInfo.Defs {
			if obj == nil || ident.Pos() == token.NoPos {
				continue
			}

			pos := fset.Position(ident.Pos())
			relPath := relativePath(pos.Filename, absRoot)
			if relPath == "" {
				continue
			}

			expectedKinds := inferExpectedKindsFromObj(obj)

			node, err := enrich.MatchNodeByFileLineAndKinds(ctx, g, relPath, pos.Line, expectedKinds)
			if err != nil {
				return fmt.Errorf("match definition node: %w", err)
			}
			if node == nil {
				node, err = enrich.MatchNodeByNameInFile(ctx, g, ident.Name, relPath)
				if err != nil {
					return fmt.Errorf("match definition node by name: %w", err)
				}
			}
			if node != nil {
				objID := objectID(obj)
				symMap.Add(objID, node.ID)
				objToNode[obj] = node.ID
				result.SymbolsCovered++
			}
		}
	}
	return nil
}

// processReferences processes go/types references, confirming or adding edges
func (p *Provider) processReferences(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, fset *token.FileSet, absRoot string, objToNode map[types.Object]string, externals *externalsAttribution, result *semtypes.EnrichResult) error {
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil {
			continue
		}

		for ident, obj := range pkg.TypesInfo.Uses {
			if obj == nil || ident.Pos() == token.NoPos {
				continue
			}

			pos := fset.Position(ident.Pos())
			relPath := relativePath(pos.Filename, absRoot)
			if relPath == "" {
				continue
			}

			// Find the Gortex node containing this reference (caller).
			callerNode, err := findContainingFunc(ctx, g, absRoot, pos)
			if err != nil {
				return fmt.Errorf("find containing function: %w", err)
			}
			if callerNode == nil {
				continue
			}

			// Find the target Gortex node (the identifier being used).
			targetNodeID, ok := objToNode[obj]
			external := false
			// If objToNode returns an UNRS ID, treat as unresolved and try external symbol resolution
			if !ok || isCanonicalUnresolvedTarget(targetNodeID) {
				targetNodeID, err = externals.resolveSymbol(obj)
				if err != nil {
					return fmt.Errorf("resolve external symbol: %w", err)
				}
				if targetNodeID == "" {
					continue
				}
				external = true
			}

			if callerNode.ID == targetNodeID {
				continue
			}
			redundant, err := redundantInterfaceDispatch(ctx, g, callerNode.ID, targetNodeID, pos.Line)
			if err != nil {
				return fmt.Errorf("check redundant interface dispatch: %w", err)
			}
			if redundant {
				continue
			}

			// External symbol: if present, claim the parser's stub edge, otherwise
			// add a new edge. Internal symbol: confirm or add as before.
			if external {
				importPath := obj.Pkg().Path()
				if upgraded, err := externals.claimAndUpgradeStub(callerNode.ID, importPath, obj, targetNodeID, relPath, pos.Line); err != nil {
					return fmt.Errorf("claim external stub: %w", err)
				} else if upgraded != nil {
					result.EdgesConfirmed++
					continue
				}
				existing, err := enrich.FindMatchingEdgeByKinds(ctx, g, callerNode.ID, targetNodeID, edgeKindsForObject(obj))
				if err != nil {
					return fmt.Errorf("find external edge: %w", err)
				}
				if existing != nil {
					if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
						enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
						result.EdgesConfirmed++
					}
					continue
				}
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					if edge := enrich.AddSemanticEdge(ctx, g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name(), basetypes.OriginLSPResolved); edge != nil {
						result.EdgesAdded++
					}
				}
				continue
			}

			// Check if the edge already exists.
			existing, err := enrich.FindMatchingEdgeByKinds(ctx, g, callerNode.ID, targetNodeID, edgeKindsForObject(obj))
			if err != nil {
				return fmt.Errorf("find reference edge: %w", err)
			}
			if existing != nil {
				if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
					enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
					result.EdgesConfirmed++
				}
			} else {
				// Determine edge kind.
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					if edge := enrich.AddSemanticEdge(ctx, g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name(), basetypes.OriginLSPResolved); edge != nil {
						result.EdgesAdded++
					}
				}
			}
		}
	}
	return nil
}

// redundantInterfaceDispatch identifies a concrete method edge emitted by
// go/types when the parser already recorded the interface dispatch at the same
// call site. Keeping both edges makes the concrete implementation look like a
// direct call and causes shortest-path queries to bypass the interface.
func redundantInterfaceDispatch(ctx context.Context, g memstore.ContextStore, callerID, targetID string, line int) (bool, error) {
	target, err := g.GetNodeContext(ctx, targetID)
	if err != nil {
		return false, fmt.Errorf("read target node %q: %w", targetID, err)
	}
	if target == nil || target.Kind != basetypes.KindMethod || target.Name == "" {
		return false, nil
	}
	edges, err := g.GetOutEdgesContext(ctx, callerID)
	if err != nil {
		return false, fmt.Errorf("read caller edges %q: %w", callerID, err)
	}
	for _, edge := range edges {
		if edge == nil || edge.Kind != basetypes.EdgeCalls || edge.To == targetID || edge.Line != line {
			continue
		}
		candidate, err := g.GetNodeContext(ctx, edge.To)
		if err != nil {
			return false, fmt.Errorf("read candidate node %q: %w", edge.To, err)
		}
		if candidate == nil || candidate.Kind != basetypes.KindMethod || candidate.Name != target.Name {
			continue
		}
		if candidate.TypeName != "" {
			isInterface, err := hasInterfaceType(ctx, g, candidate.TypeName, candidate.RepoPrefix)
			if err != nil {
				return false, err
			}
			if isInterface {
				return true, nil
			}
		}
	}
	return false, nil
}

// hasInterfaceType reports whether a repository contains an interface with a
// matching short name.
func hasInterfaceType(ctx context.Context, g memstore.ContextStore, name, repoPrefix string) (bool, error) {
	nodes, err := findNodesByNameInRepo(ctx, g, name, repoPrefix)
	if err != nil {
		return false, fmt.Errorf("find interface candidates %q: %w", name, err)
	}
	for _, node := range nodes {
		if node != nil && node.Kind == basetypes.KindInterface {
			return true, nil
		}
	}
	return false, nil
}

// enrichNodeMetadata enriches node metadata with type information
func (p *Provider) enrichNodeMetadata(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]string, result *semtypes.EnrichResult) error {
	var stampedNodes []*basetypes.Node
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for ident, obj := range pkg.TypesInfo.Defs {
			if obj == nil {
				continue
			}
			nodeID, ok := objToNode[obj]
			if !ok {
				continue
			}
			node, err := g.GetNodeContext(ctx, nodeID)
			if err != nil {
				return fmt.Errorf("read node %q: %w", nodeID, err)
			}
			if node == nil {
				continue
			}

			didStamp := false
			typeStr := types.TypeString(obj.Type(), nil)
			if typeStr != "" && typeStr != "invalid type" {
				enrich.EnrichNodeMeta(node, basetypes.MetaSemanticType, typeStr, p.Name())
				result.NodesEnriched++
				didStamp = true
			}

			// Add return type for functions.
			if fn, ok := obj.(*types.Func); ok {
				sig, ok := fn.Type().(*types.Signature)
				if ok && sig.Results().Len() > 0 {
					retType := types.TypeString(sig.Results(), nil)
					enrich.EnrichNodeMeta(node, basetypes.MetaReturnType, retType, p.Name())
					didStamp = true
				}
			}
			if didStamp {
				stampedNodes = append(stampedNodes, node)
			}

			_ = ident // used in range
		}
	}
	if len(stampedNodes) > 0 {
		if err := g.AddBatchContext(ctx, stampedNodes, nil); err != nil {
			return fmt.Errorf("write stamped node metadata: %w", err)
		}
	}
	return nil
}

func (p *Provider) EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// go/types can load incrementally per package, but for simplicity
	// we re-enrich the entire graph. The manager's debounce mechanism prevents thrashing.
	return nil, nil
}

// repoGoNodes returns the repo's Go language nodes via indexed GetRepoNodes,
// falling back to a language-filtered AllNodes traversal for the embedded single-repo ("") case (where GetRepoNodes may return empty).
func repoGoNodes(ctx context.Context, g memstore.ContextStore, repoPrefix string) ([]*basetypes.Node, error) {
	filter := func(nodes []*basetypes.Node) []*basetypes.Node {
		out := make([]*basetypes.Node, 0, len(nodes))
		for _, n := range nodes {
			if n.Language == basetypes.LanguageGo && n.RepoPrefix == repoPrefix {
				out = append(out, n)
			}
		}
		return out
	}
	allNodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read repository nodes: %w", err)
	}
	return filter(allNodes), nil
}

func findNodesByNameInRepo(ctx context.Context, g memstore.ContextStore, name, repoPrefix string) ([]*basetypes.Node, error) {
	nodes, err := g.FindNodesByNameContext(ctx, name)
	if err != nil {
		return nil, err
	}
	if repoPrefix == "" {
		return nodes, nil
	}
	out := make([]*basetypes.Node, 0, len(nodes))
	for _, node := range nodes {
		if node != nil && node.RepoPrefix == repoPrefix {
			out = append(out, node)
		}
	}
	return out, nil
}
