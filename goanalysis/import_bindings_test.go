package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

// TestCompilerImportBindings preserves default, renamed, dot and blank imports with exact source positions.
func TestCompilerImportBindings(t *testing.T) {
	const source = "package p\nimport \"sample/dep\"\nimport alias \"sample/other\"\nimport . \"sample/dot\"\nimport _ \"sample/side\"\n"
	root := t.TempDir()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join(root, "unit.go"), source, 0)
	require.NoError(t, err)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	paths := []string{"sample/dep", "sample/other", "sample/dot", "sample/side"}
	locals := []string{"dep", "alias", ".", "_"}
	for index, spec := range file.Imports {
		object := types.NewPkgName(spec.Pos(), nil, locals[index], types.NewPackage(paths[index], "declared"))
		if spec.Name == nil {
			info.Implicits[spec] = object
		} else {
			info.Defs[spec.Name] = object
		}
	}
	stash := newGoStash([]*packages.Package{nil, {}, {TypesInfo: info, Syntax: []*ast.File{nil, file, file}}}, fset, root)
	provider := NewProvider(false, nil)
	require.Nil(t, provider.ImportBindings(root))
	provider.stashes = map[string]*goStash{root: stash}
	want := []ImportBinding{
		{FilePath: "unit.go", ImportPath: paths[0], LocalName: "dep", DeclaredPackageName: "declared", StartLine: 2, StartCol: 8},
		{FilePath: "unit.go", ImportPath: paths[1], LocalName: "alias", DeclaredPackageName: "declared", StartLine: 3, StartCol: 14},
		{FilePath: "unit.go", ImportPath: paths[2], LocalName: ".", DeclaredPackageName: "declared", StartLine: 4, StartCol: 10},
		{FilePath: "unit.go", ImportPath: paths[3], LocalName: "_", DeclaredPackageName: "declared", StartLine: 5, StartCol: 10},
	}
	require.Equal(t, want, provider.ImportBindings(root))
	for _, spec := range []*ast.ImportSpec{nil, {}, {Path: &ast.BasicLit{}}, file.Imports[0]} {
		_, ok := importBindingFromSpec(spec, &types.Info{}, stash)
		require.False(t, ok)
	}
	outside := *stash
	outside.absRoot = filepath.Join(root, "other")
	_, ok := importBindingFromSpec(file.Imports[0], info, &outside)
	require.False(t, ok)
	info.Implicits[file.Imports[0]] = types.NewPkgName(file.Imports[0].Pos(), nil, "dep", nil)
	_, ok = importBindingFromSpec(file.Imports[0], info, stash)
	require.False(t, ok)
	require.Empty(t, absolutePath(""))
	require.Equal(t, root, absolutePath(root))
}

// TestGoStashImportProjectionMatchesRootOrder preserves the original root iteration and test-variant deduplication.
func TestGoStashImportProjectionMatchesRootOrder(t *testing.T) {
	root := t.TempDir()
	fset := token.NewFileSet()
	first := importProjectionPackage(t, root, fset, "z.go", "package p\nimport \"sample/z\"\n")
	second := importProjectionPackage(t, root, fset, "a.go", "package p\nimport alias \"sample/a\"\n")
	dependency := importProjectionPackage(t, root, fset, "dependency.go", "package p\nimport \"dependency/only\"\n")
	first.Imports = map[string]*packages.Package{"sample/z": dependency}
	testVariant := &packages.Package{TypesInfo: first.TypesInfo, Syntax: []*ast.File{nil, first.Syntax[0], first.Syntax[0]}}
	firstWant := ImportBinding{FilePath: "z.go", ImportPath: "sample/z", LocalName: "declared", DeclaredPackageName: "declared", StartLine: 2, StartCol: 8}
	secondWant := ImportBinding{FilePath: "a.go", ImportPath: "sample/a", LocalName: "alias", DeclaredPackageName: "declared", StartLine: 2, StartCol: 14}
	cases := []struct {
		name  string
		roots []*packages.Package
		want  []ImportBinding
	}{
		{
			name:  "original root order with repeated test variants",
			roots: []*packages.Package{nil, {}, first, second, testVariant, first},
			want:  []ImportBinding{firstWant, secondWant},
		},
		{
			name:  "root order is not sorted by filename",
			roots: []*packages.Package{second, testVariant, first, nil},
			want:  []ImportBinding{secondWant, firstWant},
		},
		{
			name:  "roots without typed import facts",
			roots: []*packages.Package{nil, {}, {Syntax: dependency.Syntax}},
			want:  []ImportBinding{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oracle := originalRootImportBindings(tc.roots, fset, root)
			require.Equal(t, tc.want, oracle)
			provider := NewProvider(false, nil)
			provider.stashes = map[string]*goStash{root: newGoStash(tc.roots, fset, root)}
			require.Equal(t, oracle, provider.ImportBindings(root))
			require.Len(t, first.Imports, 1)
			require.Same(t, dependency, first.Imports["sample/z"])
			require.Equal(t, "dependency.go", filepath.Base(fset.Position(dependency.Syntax[0].Pos()).Filename))
		})
	}
}

// TestImportBindingsRemainOwnedAcrossReplacement isolates returned values and repository-specific stash replacement.
func TestImportBindingsRemainOwnedAcrossReplacement(t *testing.T) {
	root, otherRoot := t.TempDir(), t.TempDir()
	fset := token.NewFileSet()
	first := importProjectionPackage(t, root, fset, "unit.go", "package p\nimport \"sample/first\"\n")
	other := importProjectionPackage(t, otherRoot, fset, "unit.go", "package p\nimport \"sample/other\"\n")
	replacement := importProjectionPackage(t, root, fset, "unit.go", "package p\nimport alias \"sample/replacement\"\n")
	firstStash := newGoStash([]*packages.Package{first}, fset, root)
	otherStash := newGoStash([]*packages.Package{other}, fset, otherRoot)
	provider := NewProvider(false, nil)
	provider.stashes = map[string]*goStash{root: firstStash, otherRoot: otherStash}
	firstWant := []ImportBinding{{FilePath: "unit.go", ImportPath: "sample/first", LocalName: "declared", DeclaredPackageName: "declared", StartLine: 2, StartCol: 8}}
	otherWant := []ImportBinding{{FilePath: "unit.go", ImportPath: "sample/other", LocalName: "declared", DeclaredPackageName: "declared", StartLine: 2, StartCol: 8}}
	replacementWant := []ImportBinding{{FilePath: "unit.go", ImportPath: "sample/replacement", LocalName: "alias", DeclaredPackageName: "declared", StartLine: 2, StartCol: 14}}
	returned := provider.ImportBindings(root)
	require.Equal(t, firstWant, returned)
	returned[0] = ImportBinding{}
	require.Equal(t, firstWant, provider.ImportBindings(root))
	require.Equal(t, otherWant, provider.ImportBindings(otherRoot))
	provider.stateMu.Lock()
	provider.stashes[root] = newGoStash([]*packages.Package{replacement}, fset, root)
	provider.stateMu.Unlock()
	require.Equal(t, replacementWant, provider.ImportBindings(root))
	require.Equal(t, otherWant, provider.ImportBindings(otherRoot))
	require.Same(t, otherStash, provider.stashes[otherRoot])
	require.Equal(t, firstWant, collectImportBindings(firstStash))
}

// originalRootImportBindings applies the existing import rules directly to the loader's ordered root packages.
func originalRootImportBindings(pkgs []*packages.Package, fset *token.FileSet, root string) []ImportBinding {
	stash := &goStash{fset: fset, absRoot: root}
	bindings := make([]ImportBinding, 0)
	seen := make(map[string]struct{})
	for _, pkg := range pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			bindings = appendUniqueImportBindings(bindings, seen, file, pkg.TypesInfo, stash)
		}
	}
	return bindings
}

// importProjectionPackage constructs isolated compiler import facts without loading packages or writing source fixtures.
func importProjectionPackage(t *testing.T, root string, fset *token.FileSet, filename, source string) *packages.Package {
	t.Helper()
	file, err := parser.ParseFile(fset, filepath.Join(root, filename), source, 0)
	require.NoError(t, err)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		require.NoError(t, err)
		local := "declared"
		if spec.Name != nil {
			local = spec.Name.Name
		}
		object := types.NewPkgName(spec.Pos(), nil, local, types.NewPackage(path, "declared"))
		if spec.Name == nil {
			info.Implicits[spec] = object
		} else {
			info.Defs[spec.Name] = object
		}
	}
	return &packages.Package{Syntax: []*ast.File{file}, TypesInfo: info}
}
