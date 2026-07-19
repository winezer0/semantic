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

	// 加载所有包含类型信息的 Go 包
	pkgs, fset, err := p.loadPackages(absRoot)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}

	// 缓存已加载的状态，以该仓库根目录为键，以便 LookupTypeAtLine
	// 可以从合约流水线中提供按绑定类型查询的服务，而无需
	// 再次支付 5-10s 的 loadPackages 开销 —— 并且后续仓库的增强流程
	// 在其合约被提取之前不会覆盖此仓库的状态。
	p.stateMu.Lock()
	if p.stashes == nil {
		p.stashes = make(map[string]*goStash)
	}
	p.stashes[absRoot] = &goStash{pkgs: pkgs, fset: fset, absRoot: absRoot}
	p.stateMu.Unlock()

	result := &semtypes.EnrichResult{
		Provider: p.Name(),
		Language: basetypes.LanguageGo,
	}

	// 将以下触及图的操作在后端解析互斥锁上串行化 ——
	// 其他所有边变异过程持有的同一把锁 —— 因此此过程可以
	// 与其他仓库的增强并发运行。loadPackages（昂贵的
	// go/packages 加载）已经在上面的锁外运行完毕，因此它仍然
	// 可以在仓库之间重叠；只有内存中的图构建被串行化。
	rmu := g.ResolveMutex()
	rmu.Lock()
	defer rmu.Unlock()

	// 构建符号映射：go/types 对象 → Gortex 节点 ID
	symMap := symbolmap.NewSymbolMap()
	objToNode := make(map[types.Object]string) // types.Object → Gortex node ID

	// 阶段 1：映射定义
	p.mapDefinitions(g, pkgs, fset, absRoot, symMap, objToNode, result)

	// 通过索引的仓库限定扫描来统计此仓库中的 Go 符号总数，
	// 而非遍历全图的 AllNodes（在多仓库图中，后者还会错误地
	// 将其他仓库的 Go 节点计入此仓库的覆盖率）。
	for _, n := range repoGoNodes(g, repoPrefix) {
		if n.Kind != basetypes.KindFile && n.Kind != basetypes.KindImport {
			result.SymbolsTotal++
		}
	}
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}

	// 外部符号归属：每个对外部符号的 Use 会变为
	// 一个 EdgeCalls / EdgeReferences，指向新实例化的
	// `ext::go:<importPath>::<name>` 节点，该节点自身携带一个
	// EdgeDependsOnModule 指向所属的 KindModule。以前
	// 解析器将这些调用指向无实体节点持有的存根字符串
	//（`std::fmt::Println`、`dep::github.com/.../foo::Bar`）；
	// goanalysis 将它们升级为具有 LSP 级来源的真实图节点。
	externals := newExternalsAttribution(g, pkgs, p.Name())

	// 阶段 2：处理引用 —— 确认/添加边。外部符号
	// 通过 externals.resolveSymbol 路由，因此对标准库
	// 和模块缓存包的调用会落在真实图节点上，而非
	// 解析器的存根字符串。
	p.processReferences(g, pkgs, fset, absRoot, objToNode, externals, result)

	// 将外部符号计数缝合到标准结果中。NodesEnriched
	// 之前仅为仓库内类型元数据增强而递增；这里
	// 我们展示外部符号过程添加的合成外部 + 模块节点，
	// 以便调用者可以在一个数字中看到完整的图增量。
	result.EdgesAdded += externals.edgesAdded + externals.edgesUpgraded
	result.NodesEnriched += externals.nodesAdded

	// 阶段 3：通过 go/types 的接口实现
	result.EdgesConfirmed += p.enrichImplements(g, pkgs, objToNode)
	result.EdgesAdded += p.addMissingImplements(g, pkgs, objToNode, absRoot)

	// 阶段 4：使用类型信息丰富节点元数据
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

			// 查找包含此引用的 Gortex 节点（调用方）。
			callerNode := findContainingFunc(g, absRoot, pos)
			if callerNode == nil {
				continue
			}

			// 查找目标 Gortex 节点（被使用的定义）。
			targetNodeID, ok := objToNode[obj]
			external := false
			// 如果 objToNode 返回 UNRS ID,视为未解析,尝试外部符号解析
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

			// 外部符号：如果存在，认领解析器的存根边，否则
			// 添加新边。内部符号：确认或按之前的方式添加。
			if external {
				importPath := obj.Pkg().Path()
				if upgraded := externals.claimAndUpgradeStub(callerNode.ID, importPath, obj, targetNodeID, pos.Line); upgraded != nil {
					result.EdgesConfirmed++
					continue
				}
				existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
				if existing != nil {
					if existing.Confidence < 1.0 {
						enrich.ConfirmEdgeInStore(g, existing, p.Name())
						result.EdgesConfirmed++
					}
					continue
				}
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					if edge := enrich.AddSemanticEdge(g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name()); edge != nil {
						result.EdgesAdded++
					}
				}
				continue
			}

			// 检查边是否已存在。
			existing := enrich.FindEdgeByTarget(g, callerNode.ID, targetNodeID)
			if existing != nil {
				if existing.Confidence < 1.0 {
					enrich.ConfirmEdgeInStore(g, existing, p.Name())
					result.EdgesConfirmed++
				}
			} else {
				// 确定边类型。
				kind := inferEdgeKindFromObj(obj)
				if kind != "" {
					if edge := enrich.AddSemanticEdge(g, callerNode.ID, targetNodeID, kind,
						relPath, pos.Line, p.Name()); edge != nil {
						result.EdgesAdded++
					}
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
		g.AddBatch(stampedNodes, nil)
	}
}

func (p *Provider) EnrichFile(g memstore.Store, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// go/types 可以按包增量加载，但为简单起见，
	// 我们重新增强整个图。管理器的防抖机制可防止抖动。
	return nil, nil
}

// loadPackages 加载给定目录中所有包含类型信息的 Go 包
func (p *Provider) loadPackages(dir string) ([]*packages.Package, *token.FileSet, error) {
	mode := packages.NeedName |
		packages.NeedFiles |
		packages.NeedImports |
		packages.NeedDeps |
		packages.NeedTypes |
		packages.NeedTypesInfo |
		packages.NeedSyntax |
		// NeedModule 填充 pkg.Module，以便外部符号过程可以
		// 将导入分类为标准库（Module == nil）、模块缓存
		//（Module != nil && !Main）或主模块（Module.Main）。没有它，
		// 加载器会为每个 Module 字段返回 nil，我们就无法
		// 区分标准库调用和内部包调用。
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

	// 过滤掉有错误的包（它们可能只有部分类型信息）。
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
			if n.Language == basetypes.LanguageGo && n.RepoPrefix == repoPrefix {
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
