package goanalysis

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"golang.org/x/tools/go/packages"
)

// TestProcessReferencesPreservesOccurrences checks repeated calls and reads without external tools.
func TestProcessReferencesPreservesOccurrences(t *testing.T) {
	const source = `package sample
var value string
func target() {}
func caller() {
 target(); target()
 target()
 _ = value; _ = value
}`
	for _, seeded := range []bool{false, true} {
		t.Run(fmt.Sprintf("seeded=%t", seeded), func(t *testing.T) {
			root := t.TempDir()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, filepath.Join(root, "sample.go"), source, 0)
			require.NoError(t, err)
			info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}
			_, err = new(types.Config).Check("sample", fset, []*ast.File{file}, info)
			require.NoError(t, err)
			g := memstore.New()
			objects := map[types.Object]*basetypes.Node{}
			callerID := goTestNodeID(basetypes.KindFunction, "caller", "sample.go")
			g.AddNode(&basetypes.Node{ID: callerID, Name: "caller", Kind: basetypes.KindFunction, FilePath: "sample.go", StartLine: 4, EndLine: 8})
			for ident, obj := range info.Defs {
				if ident.Name != "target" && ident.Name != "value" {
					continue
				}
				kind := basetypes.KindFunction
				if ident.Name == "value" {
					kind = basetypes.KindVariable
				}
				id := goTestNodeID(kind, ident.Name, "sample.go")
				node := &basetypes.Node{ID: id, Name: ident.Name, Kind: kind, FilePath: "sample.go"}
				objects[obj] = node
				g.AddNode(node)
			}
			var want []string
			for ident, obj := range info.Uses {
				target, ok := objects[obj]
				if !ok {
					continue
				}
				id := target.ID
				pos := fset.Position(ident.Pos())
				kind := primaryEdgeKindForObject(obj)
				want = append(want, fmt.Sprintf("%s|%s|sample.go|%d|%d|%s|go-typecheck", kind, id, pos.Line, pos.Column, basetypes.OriginLSPResolved))
				if seeded {
					g.AddEdge(&basetypes.Edge{From: callerID, To: id, Kind: kind, SourceFile: "sample.go", Line: pos.Line, SourceCol: pos.Column, Origin: basetypes.OriginASTInferred})
				}
			}
			sort.Strings(want)
			pkgs := []*packages.Package{{TypesInfo: info, Syntax: []*ast.File{file}}}
			provider := NewProvider(false, nil)
			for repeat := range 2 {
				result := &semtypes.EnrichResult{}
				require.NoError(t, provider.processReferences(t.Context(), g, pkgs, fset, root, objects, nil, result))
				edges, err := g.GetOutEdgesContext(t.Context(), callerID)
				require.NoError(t, err)
				var got []string
				for _, edge := range edges {
					got = append(got, fmt.Sprintf("%s|%s|%s|%d|%d|%s|%v", edge.Kind, edge.To, edge.SourceFile, edge.Line, edge.SourceCol, edge.Origin, edge.Meta[basetypes.MetaSemanticSource]))
				}
				sort.Strings(got)
				require.Equal(t, want, got)
				if repeat > 0 {
					require.Zero(t, result.EdgesAdded)
					require.Zero(t, result.EdgesConfirmed)
				}
			}
		})
	}
}

// TestDefinitionOccurrenceRejectsAmbiguousBindings preserves name, kind and declaration identity.
func TestDefinitionOccurrenceRejectsAmbiguousBindings(t *testing.T) {
	object := types.NewVar(token.NoPos, nil, "value", types.Typ[types.String])
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("reverse=%t", reverse), func(t *testing.T) {
			g := memstore.New()
			nodes := []*basetypes.Node{
				{ID: goTestNodeID(basetypes.KindLocal, "left", "sample.go"), Name: "value", Kind: basetypes.KindLocal, FilePath: "sample.go", StartLine: 4, StartCol: 3},
				{ID: goTestNodeID(basetypes.KindLocal, "right", "sample.go"), Name: "value", Kind: basetypes.KindLocal, FilePath: "sample.go", StartLine: 4, StartCol: 9},
				{ID: goTestNodeID(basetypes.KindLocal, "other", "sample.go"), Name: "other", Kind: basetypes.KindLocal, FilePath: "sample.go", StartLine: 4, StartCol: 9},
			}
			if reverse {
				nodes[0], nodes[2] = nodes[2], nodes[0]
			}
			for _, node := range nodes {
				g.AddNode(node)
			}
			node, err := matchDefinitionOccurrence(t.Context(), g, definitionOccurrence{file: "sample.go", position: token.Position{Line: 4, Column: 9}, object: object})
			require.NoError(t, err)
			require.NotNil(t, node)
			require.Equal(t, goTestNodeID(basetypes.KindLocal, "right", "sample.go"), node.ID)
			for _, position := range []token.Position{{Line: 4, Column: 0}, {Line: 5, Column: 9}} {
				node, err = matchDefinitionOccurrence(t.Context(), g, definitionOccurrence{file: "sample.go", position: position, object: object})
				require.NoError(t, err)
				require.Nil(t, node)
			}
		})
	}
}
