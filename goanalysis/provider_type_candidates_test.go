package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// TestGoTypeCandidatesUseStructuredDefinitions exercises the same opaque identity in argument and result slots.
func TestGoTypeCandidatesUseStructuredDefinitions(t *testing.T) {
	ctx := t.Context()
	const source = "package sample\ntype Item struct{}\nfunc echo(value Item) Item { return value }\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", source, 0)
	require.NoError(t, err)
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
	_, err = new(types.Config).Check("sample", fset, []*ast.File{file}, info)
	require.NoError(t, err)

	g := memstore.New()
	definitions := make(map[types.Object]*basetypes.Node)
	nodes := make(map[string]*basetypes.Node)
	kinds := map[string]basetypes.NodeKind{"Item": basetypes.KindType, "value": basetypes.KindParam, "echo": basetypes.KindFunction}
	for identifier, object := range info.Defs {
		kind, ok := kinds[identifier.Name]
		if !ok || object == nil {
			continue
		}
		pos := fset.Position(identifier.Pos())
		node := &basetypes.Node{
			Kind: kind, Name: identifier.Name, QualName: "sample." + identifier.Name, PkgName: "sample",
			FilePath: "sample.go", StartLine: pos.Line, StartCol: pos.Column, Language: basetypes.LanguageGo,
		}
		node.ID = node.IdentityTarget().NativeNodeID()
		definitions[object], nodes[node.Name] = node, node
		require.NoError(t, g.AddNodeContext(ctx, node))
	}
	require.Len(t, definitions, len(kinds))
	provider := NewProvider(false, nil)
	result := &semtypes.EnrichResult{}
	require.NoError(t, provider.enrichNodeMetadata(ctx, g, []*packages.Package{{TypesInfo: info}}, definitions, result))
	require.Equal(t, 2, result.EdgesAdded)
	for name, role := range map[string]basetypes.TypeCandidateRole{"value": basetypes.TypeCandidateParameter, "echo": basetypes.TypeCandidateReturn} {
		edges, err := g.GetOutEdgesContext(ctx, nodes[name].ID)
		require.NoError(t, err)
		require.Len(t, edges, 1)
		require.Equal(t, basetypes.EdgeTypeCandidate, edges[0].Kind)
		require.Equal(t, nodes["Item"].ID, edges[0].To)
		require.Equal(t, string(role), edges[0].Meta[basetypes.MetaTypeCandidateRole])
	}
}
