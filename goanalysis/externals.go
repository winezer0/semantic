package goanalysis

import (
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"golang.org/x/tools/go/packages"
)

// stdlibModuleID is the virtual module node ID for attributing Go standard library symbols.
// The Go standard library has no go.mod entry, so a single globally shared module node is created.
var stdlibModuleID = basetypes.ToNode{
	NodeKind:   basetypes.KindModule,
	Name:       basetypes.ModulePathStdlib,
	PkgName:    basetypes.ModulePathStdlib,
	Language:   basetypes.LanguageGo,
	Version:    "",
	IsResolved: true,
}.ToNodeID()

// externalsAttribution manages external symbol materialisation during a single Enrich() call.
// Contains the package index, module cache, external symbol cache, and statistical counters.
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

// newExternalsAttribution builds an external symbol management object from loaded root packages.
// Recursively traverses pkg.Imports to collect all dependency packages, ensuring resolveSymbol can find any types.Object's provenance.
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

// derivePkgName reads the PkgName from the first file's node in the graph.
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

// resolveSymbol returns the graph node ID for an external symbol, creating the node and its owning module node on first encounter.
// Returns empty string for built-in types/universe-scope objects (no Pkg) or unsupported obj types.
//
// Each external symbol gets an EdgeDependsOnModule edge pointing to its owning module node after creation.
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
