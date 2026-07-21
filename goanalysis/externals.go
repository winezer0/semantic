package goanalysis

import (
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"golang.org/x/tools/go/packages"
)

// stdlibModuleID 虚拟模块节点唯一ID，用于归属标注Go标准库符号。
// Go标准库不存在go.mod条目，因此统一创建一个全局共享的模块节点。
var stdlibModuleID = basetypes.ToNode{
	NodeKind:   basetypes.KindModule,
	Name:       basetypes.ModulePathStdlib,
	PkgName:    basetypes.ModulePathStdlib,
	Language:   basetypes.LanguageGo,
	Version:    "",
	IsResolved: true,
}.ToNodeID()

// externalsAttribution 管理单次 Enrich() 过程中的外部符号物化。
// 包含包索引、模块缓存、外部符号缓存和统计计数器。
type externalsAttribution struct {
	g            memstore.Store
	pkgByPath    map[string]*packages.Package
	moduleByPath map[string]string
	extByObj     map[types.Object]string
	provider     string

	repoPrefix     string
	nodesAdded     int
	edgesAdded     int
	edgesUpgraded  int
	modulesLinked  int
	stdlibCreated  bool
	missingPkgInfo int
}

// newExternalsAttribution 从加载的根包构建外部符号管理对象。
// 递归遍历 pkg.Imports 收集所有依赖包，确保 resolveSymbol 能找到任意 types.Object 的归属。
func newExternalsAttribution(g memstore.Store, roots []*packages.Package, provider string) *externalsAttribution {
	pkgByPath := make(map[string]*packages.Package)
	var visit func(p *packages.Package)
	visit = func(p *packages.Package) {
		if p == nil || p.PkgPath == "" {
			return
		}
		if _, seen := pkgByPath[p.PkgPath]; seen {
			return
		}
		pkgByPath[p.PkgPath] = p
		for _, imp := range p.Imports {
			visit(imp)
		}
	}
	for _, r := range roots {
		visit(r)
	}
	return &externalsAttribution{
		g:            g,
		pkgByPath:    pkgByPath,
		moduleByPath: make(map[string]string),
		extByObj:     make(map[types.Object]string),
		provider:     provider,
		repoPrefix:   derivePkgName(g, roots),
	}
}

// derivePkgName 从图中第一个文件的节点上读取 PkgName。
func derivePkgName(g memstore.Store, roots []*packages.Package) string {
	for _, r := range roots {
		if r == nil {
			continue
		}
		for _, f := range r.GoFiles {
			if nodes := g.GetFileNodes(f); len(nodes) > 0 {
				for _, n := range nodes {
					if n != nil && n.PkgName != "" {
						return n.PkgName
					}
				}
			}
		}
	}
	return ""
}

// resolveSymbol 返回外部符号的图节点ID，首次遇到时创建节点及其归属模块节点。
// 对于内置类型/宇宙作用域对象（无 Pkg）、不支持的obj类型返回空字符串。
//
// 每个外部符号创建后会附加一条 EdgeDependsOnModule 边指向其所属模块节点。
func (e *externalsAttribution) resolveSymbol(obj types.Object) string {
	if obj == nil || obj.Pkg() == nil {
		return ""
	}
	if id, ok := e.extByObj[obj]; ok {
		return id
	}

	importPath := obj.Pkg().Path()
	if importPath == "" {
		return ""
	}
	pkg, ok := e.pkgByPath[importPath]
	if !ok {
		e.missingPkgInfo++
		return ""
	}
	moduleID := e.ensureModuleNode(pkg)
	if moduleID == "" {
		return ""
	}

	kind := externalNodeKind(obj)
	if kind == "" {
		return ""
	}

	nodeID := externalNodeID(importPath, obj, pkg)
	if nodeID == "" {
		return ""
	}

	if existing := e.g.GetNode(nodeID); existing == nil {
		e.g.AddNode(buildExternalNode(nodeID, kind, importPath, moduleID, pkg, obj, e.provider))
		e.nodesAdded++
		e.g.AddEdge(&basetypes.Edge{
			From:            nodeID,
			To:              moduleID,
			Kind:            basetypes.EdgeDependsOnModule,
			Source:          packageSource(pkg),
			SourceFile:      externalFilePath(importPath),
			Line:            0,
			Confidence:      1.0,
			ConfidenceLabel: basetypes.ConfLabelExtracted,
			Origin:          basetypes.OriginLSPResolved,
			Meta: map[string]any{
				basetypes.MetaSemanticSource: e.provider,
			},
		})
		e.edgesAdded++
		e.modulesLinked++
	}
	e.extByObj[obj] = nodeID
	return nodeID
}
