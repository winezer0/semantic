package goanalysis

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"github.com/winezer0/parser/memstore"
)

// TestProviderTypeLookup exercises compiler type lookup through declaration forms and cached repository boundaries.
func TestProviderTypeLookup(t *testing.T) {
	const source = `package p
type Widget struct{}
func makeWidget() *Widget { return nil }
func f() {
 x := makeWidget()
 var y Widget
 var z = makeWidget()
 var a, b = 1, Widget{}
 x = makeWidget()
 _, _ = y, z
 _, _, _ = a, b, x
}
`
	root := t.TempDir()
	filename := filepath.Join(root, "unit.go")
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, source, 0)
	require.NoError(t, err)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	_, err = (&types.Config{}).Check("example/p", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	provider := NewProvider(false, nil)
	_, ok := provider.LookupTypeAtLine("unit.go", 5)
	require.False(t, ok)
	provider.stashes = map[string]*goStash{
		"empty": {},
		root:    newGoStash([]*packages.Package{{}, {TypesInfo: info, Syntax: []*ast.File{nil, file}}}, fset, root),
	}
	for _, line := range []int{5, 6, 7, 8, 9} {
		t.Run(string(rune('a'+line)), func(t *testing.T) {
			name, ok := provider.LookupTypeAtLine("./unit.go", line)
			require.True(t, ok)
			require.Equal(t, "Widget", name)
		})
	}
	_, ok = provider.LookupTypeAtLine("other.go", 5)
	require.False(t, ok)
	_, ok = provider.LookupTypeAtLine("unit.go", 99)
	require.False(t, ok)
	require.NoError(t, provider.Close())

	var assigns []*ast.AssignStmt
	var declarations []*ast.GenDecl
	ast.Inspect(file, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.AssignStmt:
			assigns = append(assigns, node)
		case *ast.GenDecl:
			declarations = append(declarations, node)
		}
		return true
	})
	fallback := &types.Info{Types: info.Types}
	require.Equal(t, "Widget", typeNameFromAssign(assigns[0], fallback))
	require.Empty(t, typeNameFromAssign(&ast.AssignStmt{}, info))
	require.Empty(t, typeNameFromAssign(&ast.AssignStmt{Lhs: []ast.Expr{&ast.BasicLit{}}, Rhs: []ast.Expr{&ast.BasicLit{}}}, info))
	require.Equal(t, "Widget", typeNameFromGenDecl(declarations[1], fallback))
	require.Equal(t, "Widget", typeNameFromGenDecl(declarations[2], fallback))
	require.Empty(t, typeNameFromGenDecl(declarations[0], fallback))
	require.Empty(t, unwrapTypeName(nil))
	require.Empty(t, unwrapTypeName(types.Typ[types.String]))
	widget := types.NewNamed(types.NewTypeName(token.NoPos, nil, "Widget", nil), types.NewStruct(nil, nil), nil)
	for _, wrapped := range []types.Type{widget, types.NewPointer(widget), types.NewSlice(widget), types.NewArray(widget, 2)} {
		require.Equal(t, "Widget", unwrapTypeName(wrapped))
	}
	require.Empty(t, normalizeRelPath(""))
}

// TestProviderHealthFailure distinguishes a missing toolchain from successful lifecycle calls.
func TestProviderHealthFailure(t *testing.T) {
	provider := NewProvider(false, nil)
	require.NoError(t, provider.HealthCheck(""))
	t.Setenv("PATH", "")
	require.ErrorContains(t, provider.HealthCheck(""), "go toolchain not found")
}

// TestGoStashProjectsRootOwnership rejects retention of loader packages and mutable slice containers.
func TestGoStashProjectsRootOwnership(t *testing.T) {
	file, replacement := &ast.File{}, &ast.File{}
	info := &types.Info{}
	dependency := &packages.Package{ID: "dependency", Syntax: []*ast.File{{}}, TypesInfo: &types.Info{}}
	dependency.Imports = map[string]*packages.Package{"cycle": dependency}
	root := &packages.Package{ID: "root", Syntax: []*ast.File{file, nil}, TypesInfo: info, Imports: map[string]*packages.Package{"dependency": dependency}}
	variant := &packages.Package{ID: "root [root.test]", Syntax: []*ast.File{}, TypesInfo: &types.Info{}}
	loaded := []*packages.Package{nil, root, variant}
	fset := token.NewFileSet()
	stash := newGoStash(loaded, fset, "repository")

	require.Same(t, fset, stash.fset)
	require.Equal(t, "repository", stash.absRoot)
	require.Len(t, stash.pkgs, len(loaded))
	require.Nil(t, stash.pkgs[0])
	require.Same(t, info, stash.pkgs[1].TypesInfo)
	require.Equal(t, []*ast.File{file, nil}, stash.pkgs[1].Syntax)
	require.Same(t, variant.TypesInfo, stash.pkgs[2].TypesInfo)
	require.NotNil(t, stash.pkgs[2].Syntax)
	require.Same(t, root, loaded[1])
	require.Same(t, dependency, root.Imports["dependency"])
	require.Same(t, dependency, dependency.Imports["cycle"])
	require.Same(t, file, root.Syntax[0])
	require.Empty(t, loadedPackageTypePath(reflect.TypeOf(stash), make(map[reflect.Type]bool)))

	loaded[1] = dependency
	root.Syntax[0] = replacement
	require.Same(t, file, stash.pkgs[1].Syntax[0])
	require.Same(t, info, stash.pkgs[1].TypesInfo)
}

// loadedPackageTypePath identifies a concrete loader-package field reachable from cached state types.
func loadedPackageTypePath(kind reflect.Type, visited map[reflect.Type]bool) string {
	if kind == reflect.TypeFor[packages.Package]() {
		return kind.String()
	}
	if visited[kind] {
		return ""
	}
	visited[kind] = true
	switch kind.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return loadedPackageTypePath(kind.Elem(), visited)
	case reflect.Map:
		return loadedPackageTypePath(kind.Key(), visited) + loadedPackageTypePath(kind.Elem(), visited)
	case reflect.Struct:
		for index := 0; index < kind.NumField(); index++ {
			if path := loadedPackageTypePath(kind.Field(index).Type, visited); path != "" {
				return kind.Field(index).Name + "." + path
			}
		}
	}
	return ""
}

// TestProjectedTypeLookupMatchesASTOracle preserves every queried line, including adjusted token positions.
func TestProjectedTypeLookupMatchesASTOracle(t *testing.T) {
	for _, test := range []struct {
		name, source string
	}{
		{"declarations", "package p\ntype Widget struct{}\nvar (\n a Widget\n b = &Widget{}\n)\nfunc f(){\n x,y := Widget{},&Widget{}\n x=Widget{}\n _,_=x,y\n}\n"},
		{"line_directive", "package p\ntype Widget struct{}\n//line generated.go:40\nvar global Widget\nfunc f(){ x := Widget{}; _=x }\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			pkg, fset := checkedLookupPackage(t, root, "unit.go", test.source)
			provider := NewProvider(false, nil)
			provider.stashes = map[string]*goStash{root: newGoStash([]*packages.Package{nil, {}, pkg, pkg}, fset, root)}
			for line := 0; line < 65; line++ {
				want, wantOK := lookupTypeAtLineInFile(pkg.Syntax[0], pkg.TypesInfo, fset, line)
				got, gotOK := provider.LookupTypeAtLine("./unit.go", line)
				require.Equal(t, want, got, "line %d", line)
				require.Equal(t, wantOK, gotOK, "line %d", line)
			}
		})
	}
}

// checkedLookupPackage builds isolated compiler facts without loading a module or dependency process.
func checkedLookupPackage(t *testing.T, root, name, source string) (*packages.Package, *token.FileSet) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, name), source, 0)
	require.NoError(t, err)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Types: map[ast.Expr]types.TypeAndValue{}}
	_, err = (&types.Config{}).Check("example/p", fset, []*ast.File{file}, info)
	require.NoError(t, err)
	return &packages.Package{TypesInfo: info, Syntax: []*ast.File{file}}, fset
}

// TestProjectedTypeLookupKeepsRootOrder preserves first-match behavior across test-package variants.
func TestProjectedTypeLookupKeepsRootOrder(t *testing.T) {
	root := t.TempDir()
	fset := token.NewFileSet()
	var roots []*packages.Package
	for _, name := range []string{"First", "Second"} {
		file, err := parser.ParseFile(fset, filepath.Join(root, "unit.go"), "package p\ntype "+name+" struct{}\nvar value "+name+"\n", 0)
		require.NoError(t, err)
		info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
		_, err = (&types.Config{}).Check("example/p", fset, []*ast.File{file}, info)
		require.NoError(t, err)
		roots = append(roots, &packages.Package{Syntax: []*ast.File{file}, TypesInfo: info})
	}
	provider := NewProvider(false, nil)
	provider.stashes = map[string]*goStash{root: newGoStash(roots, fset, root)}
	got, ok := provider.LookupTypeAtLine("unit.go", 3)
	require.True(t, ok)
	require.Equal(t, "First", got)
	provider.stashes[root] = newGoStash([]*packages.Package{roots[1], roots[0]}, fset, root)
	got, ok = provider.LookupTypeAtLine("unit.go", 3)
	require.True(t, ok)
	require.Equal(t, "Second", got)
}

// TestProjectedStashConcurrentReplacement lets readers finish against immutable snapshots during replacement.
func TestProjectedStashConcurrentReplacement(t *testing.T) {
	root := t.TempDir()
	var variants []*goStash
	for _, name := range []string{"First", "Second"} {
		pkg, fset := checkedLookupPackage(t, root, "unit.go", "package p\ntype "+name+" struct{}\nvar value "+name+"\n")
		variants = append(variants, newGoStash([]*packages.Package{pkg}, fset, root))
	}
	provider := NewProvider(false, nil)
	provider.stashes = map[string]*goStash{root: variants[0]}
	errorsSeen := make(chan error, 4)
	var readers sync.WaitGroup
	for reader := 0; reader < cap(errorsSeen); reader++ {
		readers.Go(func() {
			for iteration := 0; iteration < 100; iteration++ {
				name, ok := provider.LookupTypeAtLine("unit.go", 3)
				if !ok || (name != "First" && name != "Second") {
					errorsSeen <- fmt.Errorf("unexpected lookup (%q, %t)", name, ok)
					return
				}
				_ = provider.ImportBindings(root)
			}
		})
	}
	for iteration := 0; iteration < 100; iteration++ {
		provider.stateMu.Lock()
		provider.stashes[root] = variants[iteration%len(variants)]
		provider.stateMu.Unlock()
	}
	readers.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		require.NoError(t, err)
	}
}

// TestProjectedStashPreservesLoadFailure keeps the prior cache when package loading fails.
func TestProjectedStashPreservesLoadFailure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	previous, other := &goStash{absRoot: root}, &goStash{absRoot: "other"}
	provider := NewProvider(false, nil)
	provider.stashes = map[string]*goStash{root: previous, "other": other}
	_, err := provider.EnrichRepo(context.Background(), memstore.NewMemoryStore(nil, nil), "", root)
	require.ErrorContains(t, err, "load packages")
	require.Same(t, previous, provider.stashes[root])
	require.Same(t, other, provider.stashes["other"])
}

// TestProjectedStashPublishesBeforeResolutionFailure preserves publication after loading, even when canceled.
func TestProjectedStashPublishesBeforeResolutionFailure(t *testing.T) {
	// This small existing fixture is a publication-order regression gate, including in short mode.
	root, err := filepath.Abs(filepath.Join("..", "..", "vulndemo", "others", "callable-visibility", "go-same-package"))
	require.NoError(t, err)
	require.DirExists(t, root)
	resolutionErr := errors.New("test resolution unavailable")
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprintf("canceled_%t", canceled), func(t *testing.T) {
			previous, other := &goStash{absRoot: root}, &goStash{absRoot: "other"}
			provider := NewProvider(false, nil)
			provider.stashes = map[string]*goStash{root: previous, "other": other}
			store := memstore.NewMemoryStore(nil, nil)
			ctx := context.Background()
			var graph memstore.ContextStore = &stashResolutionFailure{ContextStore: store, err: resolutionErr}
			wantErr := resolutionErr
			if canceled {
				release, err := store.AcquireResolution(ctx)
				require.NoError(t, err)
				defer release()
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
				graph, wantErr = store, context.Canceled
			}
			_, err := provider.EnrichRepo(ctx, graph, "", root)
			require.ErrorIs(t, err, wantErr)
			require.NotSame(t, previous, provider.stashes[root])
			require.Same(t, other, provider.stashes["other"])
			name, ok := provider.LookupTypeAtLine("service/caller.go", 5)
			require.True(t, ok)
			require.Equal(t, "Service", name)
			require.Empty(t, loadedPackageTypePath(reflect.TypeOf(provider.stashes[root]), make(map[reflect.Type]bool)))
		})
	}
}

type stashResolutionFailure struct {
	memstore.ContextStore
	err error
}

// AcquireResolution reports an injected failure after the real package load has published its stash.
func (store *stashResolutionFailure) AcquireResolution(context.Context) (func(), error) {
	return nil, store.err
}
