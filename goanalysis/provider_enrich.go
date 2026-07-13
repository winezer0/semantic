package goanalysis

import (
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
	"go.uber.org/zap"
	"golang.org/x/tools/go/packages"
)

func (p *Provider) Enrich(g memstore.Store, repoRoot string) (*semtypes.EnrichResult, error) {
	return p.EnrichRepo(g, "", repoRoot)
}

// EnrichRepo 运行 go/types enrichment 通道，图扫描限定在 repoPrefix
// （多仓库作用域键；"" 表示单仓库/内存图）。go/packages 加载已限定到 repoRoot；
// 将图侧符号计数和 implements 边扫描限定到一个仓库，避免多仓库预热时
// 每个仓库执行全图 AllNodes/AllEdges 遍历。实现此接口使 provider 成为
// semantic.RepoScopedProvider，管理器按仓库前缀分发。
func (p *Provider) EnrichRepo(g memstore.Store, repoPrefix, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()

	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("absolute path: %w", err)
	}

	// Load all packages with type information.
	pkgs, fset, err := p.loadPackages(absRoot)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}

	// Stash the loaded state, keyed by this repo's root, so LookupTypeAtLine
	// can serve per-binding type queries from the contract pipeline without
	// paying the 5-10s loadPackages cost again — and so a later repo's enrich
	// does not clobber this repo's state before its contracts are extracted.
	p.stateMu.Lock()
	if p.stashes == nil {
		p.stashes = make(map[string]*goStash)
	}
	p.stashes[absRoot] = &goStash{pkgs: pkgs, fset: fset, absRoot: absRoot}
	p.stateMu.Unlock()

	result := &semtypes.EnrichResult{
		Provider: p.Name(),
		Language: "go",
	}

	// Serialise the graph-touching work below on the backend resolve mutex —
	// the same lock every other edge-mutating pass holds — so this pass can run
	// concurrently with other repos' enrichment. loadPackages (the expensive
	// go/packages load) already ran above, outside the lock, so it still
	// overlaps across repos; only the in-memory graph build is serialised.
	rmu := g.ResolveMutex()
	rmu.Lock()
	defer rmu.Unlock()

	// Build symbol map: go/types objects → Gortex node IDs.
	symMap := symbolmap.NewSymbolMap()
	objToNode := make(map[types.Object]string) // types.Object → Gortex node ID

	// Phase 1: Map definitions.
	p.mapDefinitions(g, pkgs, fset, absRoot, symMap, objToNode, result)

	// Count total Go symbols in this repo via the indexed repo-scoped scan
	// rather than a whole-graph AllNodes walk (which, in a multi-repo graph,
	// also wrongly counted every other repo's Go nodes against this repo's
	// coverage).
	for _, n := range repoGoNodes(g, repoPrefix) {
		if n.Kind != basetypes.KindFile && n.Kind != basetypes.KindImport {
			result.SymbolsTotal++
		}
	}
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}

	// Externals attribution: every Use of an external symbol becomes
	// an EdgeCalls / EdgeReferences targeting a freshly materialised
	// `ext::go:<importPath>::<name>` node, which itself carries an
	// EdgeDependsOnModule to the owning KindModule. Previously the
	// resolver left these calls pointing at stub strings
	// (`std::fmt::Println`, `dep::github.com/.../foo::Bar`) that no
	// node holds; goanalysis upgrades them to real graph nodes with
	// LSP-grade origin.
	externals := newExternalsAttribution(g, pkgs, p.Name())

	// Phase 2: Process references — confirm/add edges. External symbols
	// are routed through externals.resolveSymbol so calls into stdlib
	// and module-cache packages land on real graph nodes rather than
	// the resolver's stub strings.
	p.processReferences(g, pkgs, fset, absRoot, objToNode, externals, result)

	// Stitch the externals counters into the standard result. NodesEnriched
	// previously only incremented for in-repo type-meta enrichment; here
	// we surface the synthetic external + module nodes the externals
	// pass added so callers can see the full graph delta in one number.
	result.EdgesAdded += externals.edgesAdded + externals.edgesUpgraded
	result.NodesEnriched += externals.nodesAdded

	// Phase 3: Interface implementations via go/types.
	result.EdgesConfirmed += p.enrichImplements(g, pkgs, objToNode)
	result.EdgesAdded += p.addMissingImplements(g, pkgs, objToNode, absRoot)

	// Phase 4: Enrich node metadata with type info.
	p.enrichNodeMetadata(g, pkgs, objToNode, result)

	result.DurationMs = time.Since(start).Milliseconds()
	return result, nil
}

// mapDefinitions 映射 go/types 定义到 Gortex 节点
func (p *Provider) mapDefinitions(g memstore.Store, pkgs []*packages.Package, fset *token.FileSet, absRoot string, symMap *symbolmap.SymbolMap, objToNode map[types.Object]string, result *semtypes.EnrichResult) {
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

// processReferences 处理 go/types 引用，确认或添加边
func (p *Provider) processReferences(g memstore.Store, pkgs []*packages.Package, fset *token.FileSet, absRoot string, objToNode map[types.Object]string, externals *externalsAttribution, result *semtypes.EnrichResult) {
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

			// Find the containing Gortex node (the caller).
			callerNode := findContainingFunc(g, absRoot, pos)
			if callerNode == nil {
				continue
			}

			// Find the target Gortex node (the definition being used).
			targetNodeID, ok := objToNode[obj]
			external := false
			if !ok {
				targetNodeID = externals.resolveSymbol(obj)
				if targetNodeID == "" {
					continue
				}
				external = true
			}

			if callerNode.ID == targetNodeID {
				continue
			}

			// External: claim a resolver-stub edge if one exists, else
			// add a fresh edge. Internal: confirm or add as before.
			if external {
				importPath := obj.Pkg().Path()
				if upgraded := externals.claimAndUpgradeStub(callerNode.ID, importPath, obj, targetNodeID, pos.Line); upgraded != nil {
					result.EdgesConfirmed++
					continue
				}
				existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
				if existing != nil {
					if existing.Confidence < 1.0 {
						enrich.ConfirmEdge(existing, p.Name())
						result.EdgesConfirmed++
					}
					continue
				}
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					enrich.AddSemanticEdge(g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name())
					result.EdgesAdded++
				}
				continue
			}

			// Check if an edge already exists.
			existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
			if existing != nil {
				if existing.Confidence < 1.0 {
					enrich.ConfirmEdge(existing, p.Name())
					result.EdgesConfirmed++
				}
			} else {
				// Determine edge kind.
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					enrich.AddSemanticEdge(g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name())
					result.EdgesAdded++
				}
			}
		}
	}
}

// enrichNodeMetadata 使用类型信息丰富节点元数据
func (p *Provider) enrichNodeMetadata(g memstore.Store, pkgs []*packages.Package, objToNode map[types.Object]string, result *semtypes.EnrichResult) {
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
			node := g.GetNode(nodeID)
			if node == nil {
				continue
			}

			didStamp := false
			typeStr := types.TypeString(obj.Type(), nil)
			if typeStr != "" && typeStr != "invalid type" {
				enrich.EnrichNodeMeta(node, "semantic_type", typeStr, p.Name())
				result.NodesEnriched++
				didStamp = true
			}

			// Add return type for functions.
			if fn, ok := obj.(*types.Func); ok {
				sig, ok := fn.Type().(*types.Signature)
				if ok && sig.Results().Len() > 0 {
					retType := types.TypeString(sig.Results(), nil)
					enrich.EnrichNodeMeta(node, "return_type", retType, p.Name())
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
		g.AddBatch(stampedNodes, nil)
	}
}

func (p *Provider) EnrichFile(g memstore.Store, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// go/types can do incremental loading per package, but for simplicity
	// we re-enrich the whole graph. The manager's debounce prevents thrashing.
	return nil, nil
}

// loadPackages loads all Go packages in the given directory with type information.
func (p *Provider) loadPackages(dir string) ([]*packages.Package, *token.FileSet, error) {
	mode := packages.NeedName |
		packages.NeedFiles |
		packages.NeedImports |
		packages.NeedDeps |
		packages.NeedTypes |
		packages.NeedTypesInfo |
		packages.NeedSyntax |
		// NeedModule populates pkg.Module so the externals pass can
		// classify imports as stdlib (Module == nil), module_cache
		// (Module != nil && !Main), or main (Module.Main). Without
		// it the loader returns nil for every Module field and we
		// can't tell stdlib calls from internal-package calls.
		packages.NeedModule

	cfg := &packages.Config{
		Mode:  mode,
		Dir:   dir,
		Tests: p.includeTest,
		Fset:  token.NewFileSet(),
	}

	patterns := []string{"./..."}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, nil, err
	}

	// Filter out packages with errors (they may have partial type info).
	var valid []*packages.Package
	for _, pkg := range pkgs {
		if len(pkg.Errors) > 0 {
			p.logger.Debug("package has errors, using partial info",
				zap.String("pkg", pkg.PkgPath),
				zap.Int("errors", len(pkg.Errors)),
			)
		}
		if pkg.TypesInfo != nil {
			valid = append(valid, pkg)
		}
	}

	return valid, cfg.Fset, nil
}

// repoGoNodes 通过索引的 GetRepoNodes 扫描返回仓库的 Go 语言节点，
// 对嵌入的单仓库（""）路径回退到按语言过滤的 AllNodes 遍历（此时 GetRepoNodes 可能返回空）。
func repoGoNodes(g memstore.Store, repoPrefix string) []*basetypes.Node {
	filter := func(nodes []*basetypes.Node) []*basetypes.Node {
		out := make([]*basetypes.Node, 0, len(nodes))
		for _, n := range nodes {
			if n.Language == "go" && n.RepoPrefix == repoPrefix {
				out = append(out, n)
			}
		}
		return out
	}
	out := filter(g.GetRepoNodes(repoPrefix))
	if len(out) == 0 && repoPrefix == "" {
		return filter(g.AllNodes())
	}
	return out
}
