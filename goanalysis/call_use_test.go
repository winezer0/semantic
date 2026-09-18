package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsFunctionCalleeUse(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", `package p

func handler() {}
func register(any) {}
func f() {
	register(handler)
	handler()
	_ = handler
}
`, 0)
	require.NoError(t, err)

	byLine := make(map[int]*ast.Ident)
	ast.Inspect(file, func(node ast.Node) bool {
		ident, ok := node.(*ast.Ident)
		if ok && ident.Name == "handler" {
			byLine[fset.Position(ident.Pos()).Line] = ident
		}
		return true
	})

	files := []*ast.File{file}
	require.False(t, isFunctionCalleeUse(files, byLine[6]), "callback registration is a function-value reference")
	require.True(t, isFunctionCalleeUse(files, byLine[7]), "direct invocation is a call edge")
	require.False(t, isFunctionCalleeUse(files, byLine[8]), "assignment is a function-value reference")
}
