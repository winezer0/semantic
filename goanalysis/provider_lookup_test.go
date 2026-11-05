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
		root:    {absRoot: root, fset: fset, pkgs: []*packages.Package{{}, {TypesInfo: info, Syntax: []*ast.File{nil, file}}}},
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
