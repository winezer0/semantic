package goanalysis

import (
	"context"
	"fmt"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/pathmatch"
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
	ctx          context.Context
	g            memstore.ContextStore
	pkgByPath    map[string]*packages.Package
	moduleByPath map[string]string
	extByObj     map[externalSymbolKey]string
	fieldOwners  map[*types.Package]map[types.Object]fieldOwner
	provider     string

	repoPrefix     string
	nodesAdded     int
	edgesAdded     int
	edgesUpgraded  int
	modulesLinked  int
	stdlibCreated  bool
	stdlibNodeID   string
	missingPkgInfo int
	missingColumns int
	claimFailures  map[enrich.ClaimFailure]int
}

// newExternalsAttribution builds an external symbol management object from loaded root packages.
// Recursively traverses pkg.Imports to collect all dependency packages, ensuring resolveSymbol can find any types.Object's provenance.
func newExternalsAttribution(ctx context.Context, g memstore.ContextStore, roots []*packages.Package, provider, repoPrefix string) *externalsAttribution {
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
		ctx:           ctx,
		g:             g,
		pkgByPath:     pkgByPath,
		moduleByPath:  make(map[string]string),
		extByObj:      make(map[externalSymbolKey]string),
		fieldOwners:   make(map[*types.Package]map[types.Object]fieldOwner),
		provider:      provider,
		repoPrefix:    repoPrefix,
		claimFailures: make(map[enrich.ClaimFailure]int),
	}
}

// symbolForUse builds external symbol identity using cached field ownership.
func (e *externalsAttribution) symbolForUse(object types.Object, selection *types.Selection) externalSymbol {
	return externalSymbolForUse(object, selection, e.fieldOwners)
}

// resolveSymbol returns the graph node ID for an external symbol, creating the node and its owning module node on first encounter.
// Returns empty string for unsupported universe-scope objects. Methods declared
// on a predeclared named interface are materialized under the virtual builtin package.
//
// Each external symbol gets an EdgeDependsOnModule edge pointing to its owning module node after creation.
type externalSymbolKey struct {
	object       types.Object
	kind         basetypes.NodeKind
	importPath   string
	receiverType string
}

func (e *externalsAttribution) resolveSymbol(symbol externalSymbol) (string, error) {
	obj := symbol.object
	if obj == nil {
		return "", nil
	}
	key := externalSymbolKey{object: obj, kind: symbol.kind, importPath: symbol.importPath, receiverType: symbol.receiverType}
	if id, ok := e.extByObj[key]; ok {
		return id, nil
	}

	importPath := symbol.importPath
	if importPath == "" {
		return "", nil
	}
	pkg, ok := e.pkgByPath[importPath]
	if !ok && importPath == "builtin" {
		pkg = &packages.Package{PkgPath: importPath, Name: importPath}
		ok = true
	}
	if !ok {
		e.missingPkgInfo++
		return "", nil
	}
	moduleID, err := e.ensureModuleNode(pkg)
	if err != nil {
		return "", fmt.Errorf("ensure module node: %w", err)
	}
	if moduleID == "" {
		return "", nil
	}

	kind := symbol.kind
	if kind == "" {
		return "", nil
	}

	nodeID := externalNodeID(symbol, pkg)
	if nodeID == "" {
		return "", nil
	}
	if existing, err := e.findExistingExternalNode(symbol); err != nil {
		return "", fmt.Errorf("find existing external node: %w", err)
	} else if existing != "" {
		e.extByObj[key] = existing
		if err := e.ensureModuleEdge(existing, importPath, pkg, moduleID); err != nil {
			return "", fmt.Errorf("ensure module edge: %w", err)
		}
		return existing, nil
	}

	existing, err := e.g.GetNodeContext(e.ctx, nodeID)
	if err != nil {
		return "", fmt.Errorf("read external node %q: %w", nodeID, err)
	}
	if existing == nil {
		externalNode := buildExternalNode(nodeID, moduleID, pkg, symbol, e.provider)
		if err := e.g.AddNodeContext(e.ctx, externalNode); err != nil {
			return "", fmt.Errorf("add external node: %w", err)
		}
		nodeID = externalNode.ID
		e.nodesAdded++
		if err := e.g.AddEdgeContext(e.ctx, &basetypes.Edge{
			From:               nodeID,
			To:                 moduleID,
			Kind:               basetypes.EdgeDependsOnModule,
			TargetModuleClass:  packageModuleClass(pkg),
			ResolutionState:    basetypes.ResolutionExternal,
			TargetRelation:     basetypes.RelationExternalModule,
			ResolutionEvidence: basetypes.EvidenceLSP,
			SourceFile:         externalFilePath(importPath),
			Line:               0,
			Origin:             basetypes.OriginLSPResolved,
			Meta: map[string]any{
				basetypes.MetaSemanticSource: e.provider,
			},
		}); err != nil {
			return "", fmt.Errorf("add external module edge: %w", err)
		}
		e.edgesAdded++
		e.modulesLinked++
	}
	e.extByObj[key] = nodeID
	return nodeID, nil
}

// objectImportPath returns the declaring package, including supported universe methods.
func objectImportPath(obj types.Object) string {
	if obj == nil {
		return ""
	}
	if obj.Pkg() != nil {
		return obj.Pkg().Path()
	}
	fn, ok := obj.(*types.Func)
	if !ok || fn.Signature() == nil || fn.Signature().Recv() == nil || receiverTypeName(fn.Signature().Recv().Type()) == "" {
		return ""
	}
	return "builtin"
}

// findExistingExternalNode reuses a parser/resolver-created external node in the
// active repository scope. Without this lookup, semantic enrichment creates an
// unscoped duplicate and rewrites edges away from the node used by the indexer.
func (e *externalsAttribution) findExistingExternalNode(symbol externalSymbol) (string, error) {
	obj, kind, importPath := symbol.object, symbol.kind, symbol.importPath
	if kind == "" || obj == nil {
		return "", nil
	}
	var candidates []*basetypes.Node
	if e.repoPrefix != "" {
		var err error
		candidates, err = findNodesByNameInRepo(e.ctx, e.g, obj.Name(), e.repoPrefix)
		if err != nil {
			return "", fmt.Errorf("find external nodes in repo: %w", err)
		}
	} else {
		var err error
		candidates, err = e.g.FindNodesByNameContext(e.ctx, obj.Name())
		if err != nil {
			return "", fmt.Errorf("find external nodes: %w", err)
		}
	}
	wantType := symbol.receiverType
	if kind == basetypes.KindMethod {
		if sig, ok := obj.Type().(*types.Signature); ok && sig.Recv() != nil {
			wantType = receiverTypeName(sig.Recv().Type())
		}
	}
	for _, node := range candidates {
		if node == nil {
			continue
		}
		nodeInfo := pathmatch.NodeInfoFromNode(node)
		if pathmatch.CompareKinds(nodeInfo.Kind, kind) != pathmatch.MatchExact || node.Language != basetypes.LanguageGo || pathmatch.CompareModules(nodeInfo.Module, importPath) != pathmatch.MatchExact {
			continue
		}
		if wantType != "" && nodeInfo.Owner != wantType {
			continue
		}
		return node.ID, nil
	}
	return "", nil
}

func (e *externalsAttribution) ensureModuleEdge(nodeID, importPath string, pkg *packages.Package, moduleID string) error {
	edges, err := e.g.GetOutEdgesContext(e.ctx, nodeID)
	if err != nil {
		return fmt.Errorf("read module edges for %q: %w", nodeID, err)
	}
	for _, edge := range edges {
		if edge != nil && edge.Kind == basetypes.EdgeDependsOnModule && edge.To == moduleID {
			return nil
		}
	}
	e.g.AddEdgeContext(e.ctx, &basetypes.Edge{
		From: nodeID, To: moduleID, Kind: basetypes.EdgeDependsOnModule,
		TargetModuleClass: packageModuleClass(pkg), ResolutionState: basetypes.ResolutionExternal,
		TargetRelation: basetypes.RelationExternalModule, ResolutionEvidence: basetypes.EvidenceLSP,
		SourceFile: externalFilePath(importPath),
		Origin:     basetypes.OriginLSPResolved,
		Meta:       map[string]any{basetypes.MetaSemanticSource: e.provider},
	})
	e.edgesAdded++
	return nil
}
