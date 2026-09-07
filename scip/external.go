package scip

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/langmeta/stdlib"
	"github.com/winezer0/parser/memstore"
	"strings"
)

// parseSCIPExternalSymbol parses a SCIP external symbol identifier, extracting the package path and symbol name.
//
// SCIP symbol format: scip-<tool> <manager> <package> <version> <path>
//
//	Go:     scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().
//	Python: scip-python pypi requests 2.31.0 requests.Session.send().
//	TS:     scip-typescript npm lodash 4.17.0 _.debounce().
//
// Package path extraction rules:
//   - Go: use module path (github.com/foo/bar), because Go's package path = module path + subdirectory
//   - Other languages: use package name (requests, lodash, etc.), because the package name forms the unique identifier
//
// Symbol name extraction: reuses extractSymbolName logic.
func parseSCIPExternalSymbol(symbol string) (pkgPath, symName string) {
	parts := strings.Fields(symbol)
	if len(parts) < 5 {
		return "", ""
	}
	// parts[0] = scip-<tool> (e.g., "scip-go")
	// parts[1] = manager (e.g., "gomod", "pypi", "npm")
	// parts[2] = package (e.g., "github.com/foo/bar", "requests", "lodash")
	// parts[3] = version (e.g., "v1.0.0", "2.31.0")
	// parts[4:] = scoped package + symbol path
	tool := parts[0]
	// Go module paths may contain /, but SCIP format uses space-delimited fields.
	// For Go: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo()."
	// Package path = "github.com/foo/bar" (at parts[2])
	if strings.HasPrefix(tool, "scip-go") {
		pkgPath = parts[2]
	} else {
		// Other languages: the package name within the package manager namespace is the identifier.
		pkgPath = parts[2]
	}
	// Symbol name: last segment (parts[len(parts)-1]), reuses extractSymbolName.
	if len(parts) > 4 {
		symName = extractSymbolName(symbol)
	}
	return pkgPath, symName
}

// extractModuleFromSCIPSymbol extracts the module path/name from a SCIP symbol.
// Similar to parseSCIPExternalSymbol, but returns the module-level identifier (without symbol name).
//
// For Go modules: returns the full module path (e.g., "github.com/foo/bar")
// For PyPI/npm packages: returns the package name (e.g., "requests")
func extractModuleFromSCIPSymbol(symbol string) string {
	parts := strings.Fields(symbol)
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// externalNodeID constructs a normalized graph node ID for an external symbol, using the ToNode unified encoding format.
// Deprecating: ToNode generates the node ID in a standardized way.
func externalNodeID(lang, pkgPath, symName string, kind basetypes.NodeKind) string {
	if pkgPath == "" || symName == "" {
		return ""
	}
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   kind,
		Name:       symName,
		FilePath:   externalFilePath(lang, pkgPath),
		PkgName:    pkgPath,
		Language:   lang,
		IsResolved: true,
	}).ToNodeID()
}

// moduleNodeID constructs a normalized graph node ID for a module node.
// Delegates to basetypes.MakeEcoModuleNodeID, using the ToNode unified encoding format.
func moduleNodeID(lang, modulePath string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName(modulePath),
		FilePath:   externalFilePath(lang, modulePath),
		PkgName:    modulePath,
		Language:   lang,
		Version:    "",
		IsResolved: true,
	}).ToNodeID()
}

// sharedStdlibModuleID returns the normalized ID for a shared standard library module node.
// Delegates to basetypes.MakeEcoModuleNodeID, using the ToNode unified encoding format.
func sharedStdlibModuleID(lang string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ModulePathStdlib,
		FilePath:   externalFilePath(lang, basetypes.ModulePathStdlib),
		PkgName:    basetypes.ModulePathStdlib,
		Language:   lang,
		Version:    "",
		IsResolved: true,
	}).ToNodeID()
}

// kindForExternalSymbol infers the graph node type from the path portion of a SCIP external symbol.
//
// Inference rules:
//   - Symbol path contains "()." → KindFunction (function/method call)
//   - Symbol path contains "#" → KindType (type property/field)
//   - Otherwise → defaults to KindFunction
//
// Note: SCIP protocol does not provide a full type system; this inference is a best guess.
func kindForExternalSymbol(symName, fullSymbol string) basetypes.NodeKind {
	// Extract the symbol path portion: SCIP full identifier is space-delimited, the last segment is the symbol path.
	parts := strings.Fields(fullSymbol)
	path := fullSymbol
	if len(parts) > 0 {
		path = parts[len(parts)-1]
	}
	if strings.Contains(path, "().") {
		return basetypes.KindFunction
	}
	if strings.Contains(path, "#") {
		return basetypes.KindType
	}
	return basetypes.KindFunction
}

// ensureExternalNode creates or retrieves a graph node for a SCIP external symbol.
// Follows the SCIP data principle: only creates nodes that actually exist in ExternalSymbols.
//
// Each time an external node is created, it also creates the owning module node and an EdgeDependsOnModule edge.
// Returns the graph ID of the external node.
type externalNodeResult struct {
	nodeID          string
	nodeAdded       bool
	moduleEdgeAdded bool
}

func ensureExternalNode(ctx context.Context, g memstore.ContextStore, symbol, lang, provider string) (string, error) {
	result, err := ensureExternalNodeWithStats(ctx, g, symbol, lang, provider)
	if err != nil {
		return "", err
	}
	return result.nodeID, nil
}

// ensureExternalNodeWithStats creates or retrieves a graph node for a SCIP external symbol and returns actual addition stats.
func ensureExternalNodeWithStats(ctx context.Context, g memstore.ContextStore, symbol, lang, provider string) (externalNodeResult, error) {
	pkgPath, symName := parseSCIPExternalSymbol(symbol)
	if pkgPath == "" || symName == "" {
		return externalNodeResult{}, nil
	}
	// Create the external symbol node.
	kind := kindForExternalSymbol(symName, symbol)
	nodeID := externalNodeID(lang, pkgPath, symName, kind)
	if nodeID == "" {
		return externalNodeResult{}, nil
	}
	result := externalNodeResult{nodeID: nodeID}
	existing, err := g.GetNodeContext(ctx, nodeID)
	if err != nil {
		return externalNodeResult{}, fmt.Errorf("read external node %q: %w", nodeID, err)
	}
	if existing != nil {
		return result, nil
	}
	moduleClass := externalModuleClass(lang, pkgPath)
	if err := g.AddNodeContext(ctx, &basetypes.Node{
		ID:                nodeID,
		Kind:              kind,
		Name:              symName,
		QualName:          basetypes.BuildCanonicalQualName(lang, pkgPath, "", symName, kind),
		PkgName:           pkgPath,
		FilePath:          externalFilePath(lang, pkgPath),
		Language:          lang,
		ModuleClass:       moduleClass,
		ResolutionState:   basetypes.ResolutionExternal,
		DeclarationOrigin: basetypes.DeclarationSynthetic,
		Meta: map[string]any{
			basetypes.MetaSCIPSymbol:     symbol,
			basetypes.MetaSemanticSource: provider,
		},
	}); err != nil {
		return externalNodeResult{}, fmt.Errorf("add external node: %w", err)
	}
	result.nodeAdded = true
	// Create external symbol node + EdgeDependsOnModule edge.
	modulePath := extractModuleFromSCIPSymbol(symbol)
	moduleID, err := ensureModuleNode(ctx, g, modulePath, lang, provider)
	if err != nil {
		return externalNodeResult{}, fmt.Errorf("ensure module node: %w", err)
	}
	hasModuleEdge, err := hasEdge(ctx, g, nodeID, moduleID, basetypes.EdgeDependsOnModule)
	if err != nil {
		return externalNodeResult{}, fmt.Errorf("check module edge: %w", err)
	}
	if moduleID == "" || hasModuleEdge {
		return result, nil
	}
	if err := g.AddEdgeContext(ctx, &basetypes.Edge{
		From:               nodeID,
		To:                 moduleID,
		Kind:               basetypes.EdgeDependsOnModule,
		TargetModuleClass:  moduleClass,
		ResolutionState:    basetypes.ResolutionExternal,
		TargetRelation:     basetypes.RelationExternalModule,
		ResolutionEvidence: basetypes.EvidenceLSP,
		SourceFile:         externalFilePath(lang, pkgPath),
		Line:               0,
		Origin:             basetypes.OriginLSPResolved,
		Meta: map[string]any{
			basetypes.MetaSemanticSource: provider,
		},
	}); err != nil {
		return externalNodeResult{}, fmt.Errorf("add module edge: %w", err)
	}
	result.moduleEdgeAdded = true
	return result, nil
}
func hasEdge(ctx context.Context, g memstore.ContextStore, from, to string, kind basetypes.EdgeKind) (bool, error) {
	edges, err := g.GetOutEdgesContext(ctx, from)
	if err != nil {
		return false, fmt.Errorf("read outgoing edges for %q: %w", from, err)
	}
	for _, edge := range edges {
		if edge.To == to && edge.Kind == kind {
			return true, nil
		}
	}
	return false, nil
}

// ensureModuleNode creates or retrieves a KindModule node for a module path.
//
// Standard library packages (e.g., Go's fmt, Python's os) are routed to a shared module::<lang>:stdlib
// node to avoid creating separate module nodes for each stdlib package. This is consistent with
// goanalysis's module::go:stdlib handling.
func ensureModuleNode(ctx context.Context, g memstore.ContextStore, modulePath, lang, provider string) (string, error) {
	if modulePath == "" {
		return "", nil
	}
	var moduleID string
	if stdlib.IsStdLib(lang, modulePath) {
		moduleID = sharedStdlibModuleID(lang)
	} else {
		moduleID = moduleNodeID(lang, modulePath)
	}
	existing, err := g.GetNodeContext(ctx, moduleID)
	if err != nil {
		return "", fmt.Errorf("read module node %q: %w", moduleID, err)
	}
	if existing != nil {
		return moduleID, nil
	}
	target := basetypes.ToNodeFromID(moduleID)
	if err := g.AddNodeContext(ctx, &basetypes.Node{
		ID:                moduleID,
		Kind:              basetypes.KindModule,
		Name:              target.Name,
		QualName:          target.QualName,
		PkgName:           target.PkgName,
		FilePath:          target.FilePath,
		Language:          target.Language,
		ModuleClass:       externalModuleClass(lang, modulePath),
		ResolutionState:   basetypes.ResolutionExternal,
		DeclarationOrigin: basetypes.DeclarationSynthetic,
		Meta: map[string]any{
			basetypes.MetaEcosystem:      lang,
			basetypes.MetaPath:           modulePath,
			basetypes.MetaSemanticSource: provider,
		},
	}); err != nil {
		return "", fmt.Errorf("add module node: %w", err)
	}
	return moduleID, nil
}

// externalModuleClass returns the module class for a SCIP external package.
func externalModuleClass(lang, modulePath string) basetypes.ModuleClass {
	if stdlib.IsStdLib(lang, modulePath) {
		return basetypes.ModuleStandardLibrary
	}
	return basetypes.ModuleDependency
}

// externalFilePath builds a virtual file path for external symbols/modules.
// Format: ext::<lang>::<pkgPath>
func externalFilePath(lang, pkgPath string) string {
	if pkgPath == "" {
		return ""
	}
	return fmt.Sprintf("ext::%s::%s", lang, pkgPath)
}
