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

const (
	missingPackageInfoDiagnostic  = "go analysis skipped %d external symbols because package metadata was unavailable"
	diagnosticMissingPackageInfo  = "missing_package_info"
	diagnosticMissingSourceColumn = "missing_source_column"
	diagnosticClaimFailurePrefix  = "stub_claim_"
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
		if n.Kind != basetypes.KindFile {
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
	appendExternalDiagnostics(result, externals)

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

// appendExternalDiagnostics exposes non-fatal external attribution gaps.
func appendExternalDiagnostics(result *semtypes.EnrichResult, externals *externalsAttribution) {
	if result == nil || externals == nil {
		return
	}
	if result.DiagnosticCounts == nil {
		result.DiagnosticCounts = make(map[string]int)
	}
	if externals.missingPkgInfo > 0 {
		result.Diagnostics = append(result.Diagnostics, fmt.Sprintf(missingPackageInfoDiagnostic, externals.missingPkgInfo))
		result.DiagnosticCounts[diagnosticMissingPackageInfo] += externals.missingPkgInfo
	}
	if externals.missingColumns > 0 {
		result.DiagnosticCounts[diagnosticMissingSourceColumn] += externals.missingColumns
	}
	for reason, count := range externals.claimFailures {
		if reason != enrich.ClaimFailureNone && count > 0 {
			result.DiagnosticCounts[diagnosticClaimFailurePrefix+string(reason)] += count
		}
	}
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
		selections := selectedUses(pkg.TypesInfo)

		for ident, obj := range pkg.TypesInfo.Uses {
			if obj == nil || ident.Pos() == token.NoPos {
				continue
			}
			if _, ok := obj.(*types.Func); ok && !isFunctionCalleeUse(pkg.Syntax, ident) {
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
			symbol := externalSymbol{}
			// If objToNode returns an UNRS ID, treat as unresolved and try external symbol resolution
			if !ok || isCanonicalUnresolvedTarget(targetNodeID) {
				symbol = externals.symbolForUse(obj, selections[ident])
				targetNodeID, err = externals.resolveSymbol(symbol)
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
			if !methodReceiverIsInterface(obj) {
				redundant, err := redundantInterfaceDispatch(ctx, g, callerNode.ID, targetNodeID, pos.Line)
				if err != nil {
					return fmt.Errorf("check redundant interface dispatch: %w", err)
				}
				if redundant {
					continue
				}
			}

			// External symbol: if present, claim the parser's stub edge, otherwise
			// add a new edge. Internal symbol: confirm or add as before.
			if external {
				claim := referenceStubClaim{callerID: callerNode.ID, object: obj, targetID: targetNodeID, receiverType: symbol.callReceiverType, sourceFile: relPath, line: pos.Line, provider: p.Name(), absRoot: absRoot, position: pos, external: true}
				if upgraded, err := claimReferenceStub(ctx, g, externals, claim); err != nil {
					return fmt.Errorf("claim external object stub: %w", err)
				} else if upgraded {
					result.EdgesConfirmed++
					continue
				}
				existing, err := enrich.FindMatchingEdgeByKinds(ctx, g, callerNode.ID, targetNodeID, claimableEdgeKindsForObject(obj))
				if err != nil {
					return fmt.Errorf("find external edge: %w", err)
				}
				if existing != nil {
					if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
						if err := enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name()); err != nil {
							return fmt.Errorf("confirm external edge: %w", err)
						}
						result.EdgesConfirmed++
					}
					continue
				}
				kind := primaryEdgeKindForObject(obj)
				if kind != "" {
					_, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
						From: callerNode.ID, To: targetNodeID, Kind: kind,
						SourceFile: relPath, Line: pos.Line, SourceCol: sourceColumn(pos),
						Provider: p.Name(), Origin: basetypes.OriginLSPResolved,
						ReceiverType: symbol.callReceiverType,
					})
					if err != nil {
						return fmt.Errorf("persist external reference edge: %w", err)
					}
					result.EdgesAdded++
				}
				continue
			}

			claim := referenceStubClaim{callerID: callerNode.ID, object: obj, targetID: targetNodeID, sourceFile: relPath, line: pos.Line, provider: p.Name(), absRoot: absRoot, position: pos}
			if upgraded, err := claimReferenceStub(ctx, g, externals, claim); err != nil {
				return fmt.Errorf("claim internal object stub: %w", err)
			} else if upgraded {
				result.EdgesConfirmed++
				continue
			}

			// Check if the edge already exists.
			existing, err := enrich.FindMatchingEdgeByKinds(ctx, g, callerNode.ID, targetNodeID, claimableEdgeKindsForObject(obj))
			if err != nil {
				return fmt.Errorf("find reference edge: %w", err)
			}
			if existing != nil {
				if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
					if err := enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name()); err != nil {
						return fmt.Errorf("confirm reference edge: %w", err)
					}
					result.EdgesConfirmed++
				}
				if err := normalizeLocalReference(ctx, g, existing, obj); err != nil {
					return err
				}
			} else {
				// Determine edge kind.
				kind := primaryEdgeKindForObject(obj)
				if kind != "" {
					_, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
						From: callerNode.ID, To: targetNodeID, Kind: kind,
						SourceFile: relPath, Line: pos.Line, SourceCol: sourceColumn(pos),
						Provider: p.Name(), Origin: basetypes.OriginLSPResolved,
					})
					if err != nil {
						return fmt.Errorf("persist reference edge: %w", err)
					}
					result.EdgesAdded++
				}
			}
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
