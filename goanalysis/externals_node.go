package goanalysis

import (
	"fmt"
	"go/ast"
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"golang.org/x/tools/go/packages"
)

type externalSymbol struct {
	object           types.Object
	kind             basetypes.NodeKind
	importPath       string
	receiverType     string
	callReceiverType string
}

// externalSymbolForUse preserves receiver identity for selected external fields.
func externalSymbolForUse(object types.Object, selection *types.Selection, cache map[*types.Package]map[types.Object]fieldOwner) externalSymbol {
	symbol := externalSymbol{object: object, kind: externalNodeKind(object), importPath: objectImportPath(object)}
	if selection == nil {
		return symbol
	}
	callImportPath, callReceiverType := selectedReceiverIdentity(selection.Recv())
	symbol.callReceiverType = callReceiverType
	if callImportPath != "" && callReceiverType != "" {
		// Keep the selected receiver's package, independently of the promoted
		// method's declaring package, to match parser receiver evidence exactly.
		symbol.callReceiverType = callImportPath + "." + callReceiverType
	}
	if _, field := object.(*types.Var); field {
		symbol.kind = basetypes.KindField
		owner := declaringFieldReceiver(object, cache)
		symbol.importPath, symbol.receiverType = owner.importPath, owner.receiverType
		if symbol.receiverType == "" {
			symbol.importPath = callImportPath
			symbol.receiverType = callReceiverType
		}
	}
	return symbol
}

// selectedUses indexes type-checker selections by the selected identifier.
func selectedUses(info *types.Info) map[*ast.Ident]*types.Selection {
	if info == nil || len(info.Selections) == 0 {
		return nil
	}
	result := make(map[*ast.Ident]*types.Selection, len(info.Selections))
	for expression, selection := range info.Selections {
		if expression != nil && expression.Sel != nil && selection != nil {
			result[expression.Sel] = selection
		}
	}
	return result
}

// selectedReceiverIdentity returns the declaring package and selected receiver name.
func selectedReceiverIdentity(value types.Type) (string, string) {
	for {
		value = types.Unalias(value)
		pointer, ok := value.(*types.Pointer)
		if !ok {
			break
		}
		value = pointer.Elem()
	}
	named, ok := value.(*types.Named)
	if !ok || named.Obj() == nil {
		return "", ""
	}
	packagePath := ""
	if named.Obj().Pkg() != nil {
		packagePath = named.Obj().Pkg().Path()
	}
	return packagePath, named.Obj().Name()
}

// externalNodeID generates a canonical graph node ID via ToNode for an external symbol.
func externalNodeID(symbol externalSymbol, _ *packages.Package) string {
	if symbol.object == nil || symbol.importPath == "" {
		return ""
	}

	tn := basetypes.ToNode{
		NodeKind:   symbol.kind,
		Name:       symbol.object.Name(),
		PkgName:    symbol.importPath,
		TypeName:   symbol.receiverType,
		Language:   basetypes.LanguageGo,
		IsResolved: true,
	}
	if symbol.kind == basetypes.KindMethod && tn.TypeName == "" {
		if sig, ok := symbol.object.Type().(*types.Signature); ok && sig.Recv() != nil {
			tn.TypeName = receiverTypeName(sig.Recv().Type())
		}
	}
	return basetypes.CanonicalExternalTarget(tn).ToNodeID()
}

// externalNodeKind maps a types.Object to a basetypes.NodeKind.
// It distinguishes interfaces, types, methods, functions, variables, and constants;
// unsupported objects, including local or universe-scope objects, return an empty kind.
func externalNodeKind(obj types.Object) basetypes.NodeKind {
	if obj == nil {
		return ""
	}
	switch t := obj.(type) {
	case *types.Func:
		sig := t.Type().(*types.Signature)
		if sig.Recv() != nil {
			return basetypes.KindMethod
		}
		return basetypes.KindFunction
	case *types.TypeName:
		if _, isIface := t.Type().Underlying().(*types.Interface); isIface {
			return basetypes.KindInterface
		}
		return basetypes.KindType
	case *types.Var:
		return basetypes.KindVariable
	case *types.Const:
		return basetypes.KindConstant
	}
	return ""
}

// externalFilePath builds the virtual file path for an external symbol in the module cache.
// Uses ToNode to produce the canonical file node ID.
func externalFilePath(importPath string) string {
	if importPath == "" {
		return ""
	}
	return basetypes.ToNode{
		NodeKind: basetypes.KindFile,
		Name:     importPath,
		PkgName:  importPath,
		Language: basetypes.LanguageGo,
	}.ToNodeID()
}

// buildExternalNode creates an external symbol node populated with types.Object metadata.
// The node Meta contains full external symbol traceability info: source, package path, module kind, signature, etc.
// These Meta fields are relied upon by the enrich pipeline and test assertions and must not be removed arbitrarily.
func buildExternalNode(nodeID, moduleID string, pkg *packages.Package, symbol externalSymbol, provider string) *basetypes.Node {
	obj, kind, importPath := symbol.object, symbol.kind, symbol.importPath
	meta := map[string]any{
		"module_kind":                classifyPackage(pkg),
		"import_path":                importPath,
		basetypes.MetaSemanticSource: provider,
	}
	if obj != nil {
		meta[basetypes.MetaStdImport] = pkg.PkgPath
		meta[basetypes.MetaSignature] = obj.String()
	}

	// Receiver type information for method bindings
	typeName := symbol.receiverType
	sig, isFunc := obj.Type().(*types.Signature)
	if typeName == "" && isFunc && sig.Recv() != nil {
		recvName := receiverTypeName(sig.Recv().Type())
		if recvName != "" {
			typeName = recvName
			meta[basetypes.MetaReceiver] = recvName
		}
	}

	node := &basetypes.Node{
		ID:                nodeID,
		Kind:              kind,
		Name:              obj.Name(),
		QualName:          basetypes.BuildCanonicalQualName(basetypes.LanguageGo, importPath, typeName, obj.Name(), kind),
		PkgName:           importPath,
		TypeName:          typeName,
		Language:          basetypes.LanguageGo,
		ModuleClass:       packageModuleClass(pkg),
		ResolutionState:   basetypes.ResolutionExternal,
		DeclarationOrigin: basetypes.DeclarationSynthetic,
		Meta:              meta,
	}
	if packageModuleClass(pkg) == basetypes.ModuleStandardLibrary {
		node.SystemLayer = basetypes.SystemLayerStdlib
	}
	if importPath == "builtin" {
		node.SystemLayer = basetypes.SystemLayerBuiltin
	}
	return node
}

// packageModuleClass returns the structured module class of a Go package.
func packageModuleClass(pkg *packages.Package) basetypes.ModuleClass {
	if pkg != nil && pkg.Module == nil {
		return basetypes.ModuleStandardLibrary
	}
	return basetypes.ModuleDependency
}

// classifyPackage classifies a go/packages.Package by its role in the project.
// Returns: module_cache (module-cache dependency), stdlib (standard library), main (main module itself), unknown
//
// Classification rules:
//   - Module == nil → stdlib
//   - Module.Main == true → main
//   - Others → module_cache
func classifyPackage(pkg *packages.Package) string {
	if pkg == nil {
		return basetypes.ModuleKindUnknown
	}
	if pkg.Module == nil {
		return basetypes.ModuleKindStdlib
	}
	if pkg.Module.Main {
		return basetypes.ModuleKindMain
	}
	return basetypes.ModuleKindModuleCache
}

// modulePathOf returns the go.mod module identity path for package pkg.
// Returns "stdlib" for standard library; the module path for the main module; deduplicated module path for external cache.
func modulePathOf(pkg *packages.Package) string {
	if pkg == nil || pkg.Module == nil {
		return basetypes.ModulePathStdlib
	}
	mod := pkg.Module
	if mod.Replace != nil {
		mod = mod.Replace
	}
	return mod.Path
}

// receiverTypeName extracts the type name from a method receiver type, stripping pointers and package prefixes.
func receiverTypeName(typ types.Type) string {
	t := typ
	for {
		p, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return ""
	}
	return named.Obj().Name()
}

// goModuleNodeID returns the canonical graph node ID for a KindModule.
// Delegates to basetypes.MakeEcoModuleNodeID, using ToNode for uniform encoding.
func goModuleNodeID(path, version string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName(path),
		PkgName:    path,
		Language:   basetypes.LanguageGo,
		Version:    version,
		IsResolved: true,
	}).ToNodeID()
}

// shortModulePath returns the last meaningful segment of the module path.
// Strips Go modules /vN major version suffixes so github.com/foo/bar/v2 returns bar instead of v2.
func shortModulePath(path string) string {
	return basetypes.ShortModuleName(path)
}

// isMajorVersion checks whether a string is a Go modules major version suffix (v2, v3, etc.).
func isMajorVersion(s string) bool {
	return basetypes.IsMajorVersionSegment(s)
}

// ensureModuleNode creates a KindModule node for package pkg, returning the module node ID.
// Standard library shares one module::go:stdlib node; module-cache packages get individual nodes; main module packages return "".
func (e *externalsAttribution) ensureModuleNode(pkg *packages.Package) (string, error) {
	if pkg == nil {
		return "", nil
	}
	importPath := pkg.PkgPath
	if id, ok := e.moduleByPath[importPath]; ok {
		return id, nil
	}

	if pkg.Module == nil {
		moduleID := stdlibModuleID
		if e.stdlibNodeID != "" {
			moduleID = e.stdlibNodeID
		}
		if !e.stdlibCreated {
			existing, err := e.g.GetNodeContext(e.ctx, moduleID)
			if err != nil {
				return "", fmt.Errorf("read stdlib module node: %w", err)
			}
			if existing == nil {
				stdlibNode := &basetypes.Node{
					ID:                stdlibModuleID,
					Kind:              basetypes.KindModule,
					Name:              basetypes.ModulePathStdlib,
					QualName:          basetypes.ModulePathStdlib,
					PkgName:           basetypes.ModulePathStdlib,
					Language:          basetypes.LanguageGo,
					ModuleClass:       basetypes.ModuleStandardLibrary,
					ResolutionState:   basetypes.ResolutionExternal,
					DeclarationOrigin: basetypes.DeclarationSynthetic,
					Meta: map[string]any{
						basetypes.MetaEcosystem:      basetypes.LanguageGo,
						basetypes.MetaPath:           basetypes.ModulePathStdlib,
						basetypes.MetaVersion:        "",
						basetypes.MetaModuleKind:     basetypes.ModuleKindStdlib,
						basetypes.MetaSemanticSource: e.provider,
					},
				}
				if err := e.g.AddNodeContext(e.ctx, stdlibNode); err != nil {
					return "", fmt.Errorf("add stdlib module node: %w", err)
				}
				moduleID = stdlibNode.ID
				e.stdlibNodeID = moduleID
				e.nodesAdded++
			} else {
				moduleID = existing.ID
				e.stdlibNodeID = moduleID
			}
			e.stdlibCreated = true
		}
		e.moduleByPath[importPath] = moduleID
		return moduleID, nil
	}

	if pkg.Module.Main {
		e.moduleByPath[importPath] = ""
		return "", nil
	}

	mod := pkg.Module
	if mod.Replace != nil {
		mod = mod.Replace
	}
	moduleID := goModuleNodeID(mod.Path, mod.Version)
	existing, err := e.g.GetNodeContext(e.ctx, moduleID)
	if err != nil {
		return "", fmt.Errorf("read module node: %w", err)
	}
	if existing == nil {
		meta := map[string]any{
			"ecosystem":                  basetypes.LanguageGo,
			"path":                       mod.Path,
			"version":                    mod.Version,
			"module_kind":                basetypes.ModuleKindModuleCache,
			"indirect":                   mod.Indirect,
			basetypes.MetaSemanticSource: e.provider,
		}
		if pkg.Module.Replace != nil {
			meta[basetypes.MetaReplace] = mod.Path + "@" + mod.Version
			meta[basetypes.MetaReplacedPath] = pkg.Module.Path
		}
		moduleNode := &basetypes.Node{
			ID:                moduleID,
			Kind:              basetypes.KindModule,
			Name:              shortModulePath(mod.Path),
			QualName:          mod.Path,
			PkgName:           mod.Path,
			Language:          basetypes.LanguageGo,
			Version:           mod.Version,
			ModuleClass:       basetypes.ModuleDependency,
			ResolutionState:   basetypes.ResolutionExternal,
			DeclarationOrigin: basetypes.DeclarationSynthetic,
			Meta:              meta,
		}
		if err := e.g.AddNodeContext(e.ctx, moduleNode); err != nil {
			return "", fmt.Errorf("add module node: %w", err)
		}
		moduleID = moduleNode.ID
		e.nodesAdded++
	}
	e.moduleByPath[importPath] = moduleID
	return moduleID, nil
}
