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
	rmu := g.ResolveMutex()
	rmu.Lock()
	defer rmu.Unlock()

	// Build symbol map: go/types objects → Gortex node IDs
	symMap := symbolmap.NewSymbolMap()
	objToNode := make(map[types.Object]string) // types.Object → Gortex node ID

	// Phase 1: map definitions
	p.mapDefinitions(ctx, g, pkgs, fset, absRoot, symMap, objToNode, result)

	// Count total Go symbols in this repo via indexed repo-scoped scanning,
	// rather than iterating AllNodes on the full graph (which in multi-repo graphs would
	// incorrectly count other repos' Go nodes toward this repo's coverage).
	for _, n := range repoGoNodes(ctx, g, repoPrefix) {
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
	p.processReferences(ctx, g, pkgs, fset, absRoot, objToNode, externals, result)

	// Stitch external symbol counts into the standard result. NodesEnriched
	// was previously only incremented for intra-repo type metadata enrichment;
	// here we also account for the synthetic external + module nodes added
	// by the external symbol process, so callers see the full graph delta in one figure.
	result.EdgesAdded += externals.edgesAdded + externals.edgesUpgraded
	result.NodesEnriched += externals.nodesAdded

	// Phase 3: interface implementation via go/types
	result.EdgesConfirmed += p.enrichImplements(ctx, g, pkgs, objToNode)
	result.EdgesAdded += p.addMissingImplements(ctx, g, pkgs, objToNode, absRoot)

	// Phase 4: enrich node metadata with type information
	p.enrichNodeMetadata(ctx, g, pkgs, objToNode, result)

	result.DurationMs = time.Since(start).Milliseconds()
	return result, nil
}

// mapDefinitions maps go/types definitions to Gortex nodes
func (p *Provider) mapDefinitions(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, fset *token.FileSet, absRoot string, symMap *symbolmap.SymbolMap, objToNode map[types.Object]string, result *semtypes.EnrichResult) {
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

			node := enrich.MatchNodeByFileLineAndKinds(g, relPath, pos.Line, expectedKinds)
			if node == nil {
				node = enrich.MatchNodeByNameInFile(g, ident.Name, relPath)
			}
			if node != nil {
				objID := objectID(obj)
				symMap.Add(objID, node.ID)
				objToNode[obj] = node.ID
				result.SymbolsCovered++
			}
		}
	}
}

// processReferences processes go/types references, confirming or adding edges
func (p *Provider) processReferences(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, fset *token.FileSet, absRoot string, objToNode map[types.Object]string, externals *externalsAttribution, result *semtypes.EnrichResult) {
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
			callerNode := findContainingFunc(g, absRoot, pos)
			if callerNode == nil {
				continue
			}

			// Find the target Gortex node (the identifier being used).
			targetNodeID, ok := objToNode[obj]
			external := false
			// If objToNode returns an UNRS ID, treat as unresolved and try external symbol resolution
			if !ok || isCanonicalUnresolvedTarget(targetNodeID) {
				targetNodeID = externals.resolveSymbol(obj)
				if targetNodeID == "" {
					continue
				}
				external = true
			}

			if callerNode.ID == targetNodeID {
				continue
			}
			if redundantInterfaceDispatch(g, callerNode.ID, targetNodeID, pos.Line) {
				continue
			}

			// External symbol: if present, claim the parser's stub edge, otherwise
			// add a new edge. Internal symbol: confirm or add as before.
			if external {
				importPath := obj.Pkg().Path()
				if upgraded := externals.claimAndUpgradeStub(callerNode.ID, importPath, obj, targetNodeID, pos.Line); upgraded != nil {
					result.EdgesConfirmed++
					continue
				}
				existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
				if existing != nil {
					if existing.Confidence < 1.0 {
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
			existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
			if existing != nil {
				if existing.Confidence < 1.0 {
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
}

// redundantInterfaceDispatch identifies a concrete method edge emitted by
// go/types when the parser already recorded the interface dispatch at the same
// call site. Keeping both edges makes the concrete implementation look like a
// direct call and causes shortest-path queries to bypass the interface.
func redundantInterfaceDispatch(g memstore.ContextStore, callerID, targetID string, line int) bool {
	target := memstore.MustReadNode(context.Background(), g, targetID)
	if target == nil || target.Kind != basetypes.KindMethod || target.Name == "" {
		return false
	}
	for _, edge := range memstore.MustReadOutEdges(context.Background(), g, callerID) {
		if edge == nil || edge.Kind != basetypes.EdgeCalls || edge.To == targetID || edge.Line != line {
			continue
		}
		candidate := memstore.MustReadNode(context.Background(), g, edge.To)
		if candidate == nil || candidate.Kind != basetypes.KindMethod || candidate.Name != target.Name {
			continue
		}
		if candidate.TypeName != "" && hasInterfaceType(g, candidate.TypeName, candidate.RepoPrefix) {
			return true
		}
	}
	return false
}

// hasInterfaceType reports whether a repository contains an interface with a
// matching short name.
func hasInterfaceType(g memstore.ContextStore, name, repoPrefix string) bool {
	for _, node := range memstore.MustReadNodesByNameInRepo(context.Background(), g, name, repoPrefix) {
		if node != nil && node.Kind == basetypes.KindInterface {
			return true
		}
	}
	return false
}

// enrichNodeMetadata enriches node metadata with type information
func (p *Provider) enrichNodeMetadata(ctx context.Context, g memstore.ContextStore, pkgs []*packages.Package, objToNode map[types.Object]string, result *semtypes.EnrichResult) {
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
			node := memstore.MustReadNode(context.Background(), g, nodeID)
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
		g.AddBatchContext(ctx, stampedNodes, nil)
	}
}

func (p *Provider) EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// go/types can load incrementally per package, but for simplicity
	// we re-enrich the entire graph. The manager's debounce mechanism prevents thrashing.
	return nil, nil
}

// repoGoNodes returns the repo's Go language nodes via indexed GetRepoNodes,
// falling back to a language-filtered AllNodes traversal for the embedded single-repo ("") case (where GetRepoNodes may return empty).
func repoGoNodes(ctx context.Context, g memstore.ContextStore, repoPrefix string) []*basetypes.Node {
	filter := func(nodes []*basetypes.Node) []*basetypes.Node {
		out := make([]*basetypes.Node, 0, len(nodes))
		for _, n := range nodes {
			if n.Language == basetypes.LanguageGo && n.RepoPrefix == repoPrefix {
				out = append(out, n)
			}
		}
		return out
	}
	out := filter(memstore.MustReadRepoNodes(context.Background(), g, repoPrefix))
	if len(out) == 0 && repoPrefix == "" {
		return filter(memstore.MustReadAllNodes(context.Background(), g))
	}
	return out
}
