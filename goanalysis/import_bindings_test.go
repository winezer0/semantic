package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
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
	stash := &goStash{absRoot: root, fset: fset, pkgs: []*packages.Package{nil, {}, {TypesInfo: info, Syntax: []*ast.File{nil, file, file}}}}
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
