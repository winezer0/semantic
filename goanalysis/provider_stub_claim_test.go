package goanalysis

import (
	"context"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
)

// TestClaimReferenceStubPrefersDeclarationOwner verifies map iteration cannot hide a parameter type stub.
func TestClaimReferenceStubPrefersDeclarationOwner(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	callerID := goTestNodeID(basetypes.KindClosure, "closure", "main.go")
	paramID := goTestNodeID(basetypes.KindParam, "via", "main.go")
	targetID := basetypes.ToNode{NodeKind: basetypes.KindType, Name: "Request", PkgName: "net/http", Language: basetypes.LanguageGo, IsResolved: true}.InitToNodeID()
	unresolved := basetypes.ToNode{NodeKind: basetypes.KindType, Name: "Request", Language: basetypes.LanguageGo}.InitToNodeID()
	g.AddNode(&basetypes.Node{ID: callerID, Kind: basetypes.KindClosure, FilePath: "main.go", StartLine: 7, EndLine: 8})
	g.AddNode(&basetypes.Node{ID: paramID, Kind: basetypes.KindParam, Name: "via", FilePath: "main.go", StartLine: 7, StartCol: 20, EndLine: 7})
	g.AddEdge(&basetypes.Edge{From: callerID, To: targetID, Kind: basetypes.EdgeReferences, SourceFile: "main.go", Line: 7, TargetModuleClass: basetypes.ModuleStandardLibrary})
	g.AddEdge(&basetypes.Edge{From: paramID, To: unresolved, Kind: basetypes.EdgeReferences, SourceFile: "main.go", Line: 7})
	pkg := types.NewPackage("net/http", "http")
	obj := types.NewTypeName(token.NoPos, pkg, "Request", types.NewStruct(nil, nil))

	upgraded, err := claimReferenceStub(context.Background(), g, nil, referenceStubClaim{
		callerID: callerID, object: obj, targetID: targetID, sourceFile: "main.go", line: 7,
		provider: "test", absRoot: "/repo", position: token.Position{Filename: "/repo/main.go", Line: 7, Column: 30},
	})
	require.NoError(t, err)
	require.True(t, upgraded)
	edge, err := g.GetOutEdgesContext(context.Background(), paramID)
	require.NoError(t, err)
	require.Len(t, edge, 1)
	require.Equal(t, targetID, edge[0].To)
}
