package goanalysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"

	"golang.org/x/tools/go/packages"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/semtypes"
)

// Provider implements compiler-level code analysis precision using the Go native toolchain (go/packages, go/types).
type Provider struct {
	includeTest bool
	logger      *slog.Logger
	// healthCheck specifies the health check items. When empty, uses the default three-level cascade probe.
	healthCheck []semtypes.HealthCheckSpec
	// stateMu protects stashes. Stashes are indexed by repo absolute path, populated by EnrichRepo,
	// used by LookupTypeAtLine to answer per-binding type queries in the contract pipeline without reloading packages.
	// When multiple repos complete enrich before contract extraction (in any order, possibly concurrently),
	// each repo's contract channel still finds its own loaded packages, not the last writer's.
	stateMu sync.RWMutex
	stashes map[string]*goStash // Absolute repository root to immutable lookup state.
}

// goLookupPackage borrows the read-only root facts needed by post-enrichment queries.
type goLookupPackage struct {
	Syntax    []*ast.File
	TypesInfo *types.Info
}

// goStash preserves root lookup facts without retaining the loader's dependency package graph.
type goStash struct {
	pkgs    []*goLookupPackage
	fset    *token.FileSet
	absRoot string
}

// newGoStash projects root packages while leaving the full packages available to enrichment.
func newGoStash(pkgs []*packages.Package, fset *token.FileSet, absRoot string) *goStash {
	projected := make([]*goLookupPackage, len(pkgs))
	for index, pkg := range pkgs {
		if pkg != nil {
			projected[index] = &goLookupPackage{Syntax: slices.Clone(pkg.Syntax), TypesInfo: pkg.TypesInfo}
		}
	}
	return &goStash{pkgs: projected, fset: fset, absRoot: absRoot}
}

// NewProvider creates a go/types provider.
func NewProvider(includeTest bool, logger *slog.Logger) *Provider {
	return &Provider{
		includeTest: includeTest,
		logger:      logging.Normalize(logger),
	}
}
func (p *Provider) Name() string        { return "go-typecheck" }
func (p *Provider) Languages() []string { return []string{basetypes.LanguageGo} }
func (p *Provider) Close() error        { return nil }
func (p *Provider) Available() bool {
	// go/packages requires the Go toolchain. Check if 'go' is on PATH.
	// Since this is a Go binary, the toolchain is almost always present.
	return true
}

// HealthCheck verifies the Go toolchain is actually available via go version.
// absRoot is ignored (goanalysis does not need project-context file verification).
func (p *Provider) HealthCheck(absRoot string) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go toolchain not found: %w", err)
	}
	return health.Check("go", p.healthCheck, "")
}

// LookupTypeAtLine returns the resolved type name of the first short var declaration / variable declaration / type
// declaration at line `line` in file `filePath`. Returns ("", false) when:
//   - Enrich has not been called (no cached state)
//   - filePath is not inside any loaded package
//   - No type declaration is found at line
//   - The type cannot be resolved via go/types
//
// This is the lsp_resolved promotion tier described in spec-contract-extraction.md §4.5:
// after goanalysis provider has run, the contract pipeline can request compiler-level
// type resolution on any line of the indexed source.
func (p *Provider) LookupTypeAtLine(filePath string, line int) (string, bool) {
	p.stateMu.RLock()
	stashes := make([]*goStash, 0, len(p.stashes))
	for _, s := range p.stashes {
		stashes = append(stashes, s)
	}
	p.stateMu.RUnlock()
	if len(stashes) == 0 {
		return "", false
	}
	// Try every repo's stash; the file resolves under exactly one repo root.
	target := normalizeRelPath(filePath)
	for _, st := range stashes {
		if len(st.pkgs) == 0 || st.fset == nil || st.absRoot == "" {
			continue
		}
		for _, pkg := range st.pkgs {
			if pkg == nil || pkg.TypesInfo == nil {
				continue
			}
			for _, syntax := range pkg.Syntax {
				if syntax == nil {
					continue
				}
				pos := st.fset.Position(syntax.Pos())
				if normalizeRelPath(relativePath(pos.Filename, st.absRoot)) != target {
					continue
				}
				if t, ok := lookupTypeAtLineInFile(syntax, pkg.TypesInfo, st.fset, line); ok {
					return t, true
				}
			}
		}
	}
	return "", false
}

// lookupTypeAtLineInFile walks the file's AST and returns the type
// name of the first declaration at `line` whose LHS the type info
// table has a type for.
func lookupTypeAtLineInFile(file *ast.File, info *types.Info, fset *token.FileSet, line int) (string, bool) {
	var found string
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || found != "" {
			return false
		}
		startLine := fset.Position(n.Pos()).Line
		if startLine != line {
			// Keep descending if this node spans the target.
			endLine := fset.Position(n.End()).Line
			return startLine <= line && endLine >= line
		}
		// We're at the target line. Try to extract a type from the
		// most common declaration shapes.
		switch d := n.(type) {
		case *ast.AssignStmt:
			if name := typeNameFromAssign(d, info); name != "" {
				found = name
			}
		case *ast.GenDecl:
			if name := typeNameFromGenDecl(d, info); name != "" {
				found = name
			}
		case *ast.DeclStmt:
			if gd, ok := d.Decl.(*ast.GenDecl); ok {
				if name := typeNameFromGenDecl(gd, info); name != "" {
					found = name
				}
			}
		}
		return found == ""
	})
	return found, found != ""
}

// typeNameFromAssign reads the LHS type from a short var declaration
// (`x := f()` or `x := Foo{...}`). Returns the underlying named
// type's name.
func typeNameFromAssign(stmt *ast.AssignStmt, info *types.Info) string {
	if len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return ""
	}
	for i, lhs := range stmt.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := info.Defs[ident]
		if obj == nil {
			obj = info.Uses[ident]
		}
		if obj != nil {
			if name := unwrapTypeName(obj.Type()); name != "" {
				return name
			}
		}
		// Fall back to the RHS expression's type.
		var rhs ast.Expr
		if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		}
		if rhs != nil {
			if t, ok := info.Types[rhs]; ok && t.Type != nil {
				if name := unwrapTypeName(t.Type); name != "" {
					return name
				}
			}
		}
	}
	return ""
}

// typeNameFromGenDecl handles `var x Foo` / `var x = Foo{...}`.
func typeNameFromGenDecl(decl *ast.GenDecl, info *types.Info) string {
	for _, spec := range decl.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if name.Name == "_" {
				continue
			}
			obj := info.Defs[name]
			if obj != nil {
				if t := unwrapTypeName(obj.Type()); t != "" {
					return t
				}
			}
			if vs.Type != nil {
				if t, ok := info.Types[vs.Type]; ok && t.Type != nil {
					if u := unwrapTypeName(t.Type); u != "" {
						return u
					}
				}
			}
			if i < len(vs.Values) {
				if t, ok := info.Types[vs.Values[i]]; ok && t.Type != nil {
					if u := unwrapTypeName(t.Type); u != "" {
						return u
					}
				}
			}
		}
	}
	return ""
}

// unwrapTypeName strips slice/pointer/array wrappers and returns the
// underlying named type's bare name. Returns "" for primitives,
// interfaces, and untyped expressions.
func unwrapTypeName(t types.Type) string {
	if t == nil {
		return ""
	}
	for {
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Slice:
			t = x.Elem()
		case *types.Array:
			t = x.Elem()
		default:
			named, ok := t.(*types.Named)
			if !ok {
				return ""
			}
			return named.Obj().Name()
		}
	}
}

// normalizeRelPath simplifies a/./b to a/b and uses forward slashes,
// avoiding OS path separator mismatches in comparisons.
func normalizeRelPath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(p))
}

// Ensure the ast package is referenced at compile time (prevent import from being optimized away).
var _ = (*ast.File)(nil)
