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

func TestExternalStubClaimUsesColumnAndRequiresUniqueFallback(t *testing.T) {
	pkg := types.NewPackage("fmt", "fmt")
	object := types.NewFunc(token.NoPos, pkg, "Println", types.NewSignatureType(nil, nil, nil, nil, nil, false))
	caller := goTestNodeID(basetypes.KindFunction, "Use", "main.go")
	target := basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: "Println", PkgName: "fmt", IsResolved: true}.InitToNodeID()
	resolved := basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: "Println", PkgName: "fmt", FilePath: "stdlib/fmt.go", IsResolved: true}.InitToNodeID()
	columnA, columnB := 2, 12

	t.Run("column selects exact callsite", func(t *testing.T) {
		graph := graph_memory.New()
		first := &basetypes.Edge{From: caller, To: target, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 8, SourceCol: columnA, TargetModuleClass: basetypes.ModuleStandardLibrary}
		second := &basetypes.Edge{From: caller, To: target, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 8, SourceCol: columnB, TargetModuleClass: basetypes.ModuleStandardLibrary}
		graph.AddEdge(first)
		graph.AddEdge(second)
		externals := &externalsAttribution{ctx: context.Background(), g: graph, provider: "test"}
		claimed, err := externals.claimAndUpgradeStub(externalStubClaim{callerID: caller, importPath: "fmt", object: object, newTarget: resolved, sourceFile: "main.go", line: 8, column: &columnB})
		require.NoError(t, err)
		require.Same(t, second, claimed)
		require.Equal(t, target, first.To)
		require.Equal(t, resolved, second.To)
	})

	t.Run("missing column keeps ambiguous stubs", func(t *testing.T) {
		graph := graph_memory.New()
		graph.AddEdge(&basetypes.Edge{From: caller, To: target, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 8, SourceCol: columnA, TargetModuleClass: basetypes.ModuleStandardLibrary})
		graph.AddEdge(&basetypes.Edge{From: caller, To: target, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 8, SourceCol: columnB, TargetModuleClass: basetypes.ModuleStandardLibrary})
		externals := &externalsAttribution{ctx: context.Background(), g: graph, provider: "test"}
		claimed, err := externals.claimAndUpgradeStub(externalStubClaim{callerID: caller, importPath: "fmt", object: object, newTarget: resolved, sourceFile: "main.go", line: 8})
		require.NoError(t, err)
		require.Nil(t, claimed)
	})
}

// TestReceiverClaimAllowsCallAndDeclarationReceiverDifference checks promoted interface methods.
func TestReceiverClaimAllowsCallAndDeclarationReceiverDifference(t *testing.T) {
	pkg := types.NewPackage("io", "io")
	closer := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Closer", nil), types.NewInterfaceType(nil, nil), nil)
	receiver := types.NewVar(token.NoPos, pkg, "receiver", closer)
	method := types.NewFunc(token.NoPos, pkg, "Close", types.NewSignatureType(receiver, nil, nil, nil, nil, false))
	require.True(t, methodReceiverIsInterface(method))
	candidate := basetypes.ToNode{
		NodeKind: basetypes.KindMethod, Name: "Close", Method: "Close", PkgName: "wrapper",
		TypeName: "ReadCloser", Language: basetypes.LanguageGo, IsResolved: true,
	}.InitToNodeID()
	resolved := basetypes.ToNode{
		NodeKind: basetypes.KindMethod, Name: "Close", PkgName: "io",
		TypeName: "Closer", Language: basetypes.LanguageGo, IsResolved: true,
	}.InitToNodeID()
	graph := graph_memory.New()
	caller := goTestNodeID(basetypes.KindFunction, "Use", "main.go")
	edge := &basetypes.Edge{
		From: caller, To: candidate, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 8,
		TargetModuleClass: basetypes.ModuleStandardLibrary, ResolutionState: basetypes.ResolutionExternal,
		Meta: map[string]any{basetypes.MetaReceiverType: "ReadCloser"},
	}
	graph.AddEdge(edge)
	externals := &externalsAttribution{ctx: context.Background(), g: graph, provider: "test"}
	claimed, err := externals.claimAndUpgradeStub(externalStubClaim{
		callerID: caller, importPath: "io", object: method, newTarget: resolved,
		receiverType: "ReadCloser", sourceFile: "main.go", line: 8,
	})
	require.NoError(t, err)
	require.Same(t, edge, claimed)
	require.Equal(t, resolved, edge.To)
}

// TestQualifiedReceiverClaimPreservesPackageBoundary checks promoted methods without conflating same-named receiver types.
func TestQualifiedReceiverClaimPreservesPackageBoundary(t *testing.T) {
	pkg := types.NewPackage("io", "io")
	closer := types.NewNamed(types.NewTypeName(token.NoPos, pkg, "Closer", nil), types.NewInterfaceType(nil, nil), nil)
	receiver := types.NewVar(token.NoPos, pkg, "receiver", closer)
	method := types.NewFunc(token.NoPos, pkg, "Close", types.NewSignatureType(receiver, nil, nil, nil, nil, false))
	candidate := basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Close", Method: "Close",
		PkgName: "example.com/wrapper", TypeName: "ReadCloser", Language: basetypes.LanguageGo, IsResolved: true}.InitToNodeID()
	resolved := basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Close", PkgName: "io",
		TypeName: "Closer", Language: basetypes.LanguageGo, IsResolved: true}.InitToNodeID()
	for _, test := range []struct {
		name, receiver string
		wantClaim      bool
	}{
		{"qualified promoted receiver", "example.com/wrapper.ReadCloser", true},
		{"short name does not establish package identity", "ReadCloser", false},
		{"same name in another package", "example.com/other.ReadCloser", false},
		{"different selected receiver", "example.com/wrapper.Writer", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			graph := graph_memory.New()
			caller := goTestNodeID(basetypes.KindFunction, "Use", "main.go")
			column := 2
			edge := &basetypes.Edge{From: caller, To: candidate, Kind: basetypes.EdgeCalls,
				SourceFile: "main.go", Line: 8, SourceCol: column, TargetModuleClass: basetypes.ModuleDependency,
				ResolutionState: basetypes.ResolutionExternal, Meta: map[string]any{basetypes.MetaReceiverType: test.receiver}}
			graph.AddEdge(edge)
			externals := &externalsAttribution{ctx: t.Context(), g: graph, provider: "test"}
			claimed, err := externals.claimAndUpgradeStub(externalStubClaim{callerID: caller, importPath: "io",
				object: method, newTarget: resolved, receiverType: "example.com/wrapper.ReadCloser",
				sourceFile: "main.go", line: 8, column: &column})
			require.NoError(t, err)
			if test.wantClaim {
				require.Same(t, edge, claimed)
				require.Equal(t, resolved, edge.To)
			} else {
				require.Nil(t, claimed)
				require.Equal(t, candidate, edge.To)
			}
		})
	}
}
