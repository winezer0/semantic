package enrich

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
)

func TestClaimBestStubCandidate_UniqueHighestScore(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	stubTarget := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "run", IsResolved: false}.ToNodeID()
	callerID := resolvedTestID(basetypes.KindFunction, "main", "main.c")
	g.AddEdge(&basetypes.Edge{From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, Line: 12})
	g.AddEdge(&basetypes.Edge{From: callerID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "other", IsResolved: false}.ToNodeID(), Kind: basetypes.EdgeCalls, Line: 12})

	newTarget := basetypes.ToNode{
		FilePath:   "func_call.c",
		Name:       "run",
		NodeKind:   basetypes.KindFunction,
		StartLine:  1,
		StartCol:   0,
		PkgName:    "",
		TypeName:   "",
		ArgCount:   nil,
		IsResolved: true,
	}.ToNodeID()

	claimed, err := ClaimBestStubCandidate(context.Background(), g, ClaimSpec{
		FromID:      callerID,
		Kind:        basetypes.EdgeCalls,
		NewTargetID: newTarget,
		Line:        12,
	}, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	require.Equal(t, newTarget, claimed.To)
}

// TestClaimBestStubCandidateUsesNativeTargetFacts exercises an exact semantic replacement with opaque IDs.
func TestClaimBestStubCandidateUsesNativeTargetFacts(t *testing.T) {
	ctx := context.Background()
	graph := graph_memory.New()
	caller := &basetypes.Node{Kind: basetypes.KindFunction, Name: "main", FilePath: "main.go"}
	method := &basetypes.Node{Kind: basetypes.KindMethod, Name: "Run", TypeName: "Worker", PkgName: "project", FilePath: "worker.go"}
	caller.ID = caller.IdentityTarget().NativeNodeID()
	method.ID = method.IdentityTarget().NativeNodeID()
	require.NoError(t, graph.AddBatchContext(ctx, []*basetypes.Node{caller, method}, nil))

	virtual := basetypes.ToNode{NodeKind: method.Kind, Name: method.Name, TypeName: method.TypeName, PkgName: method.PkgName}
	virtual.ID = virtual.NativeNodeID()
	edge := &basetypes.Edge{From: caller.ID, Kind: basetypes.EdgeCalls, SourceFile: caller.FilePath, Line: 12, SourceCol: 7}
	edge.SetTarget(virtual)
	corrupt := *edge
	corrupt.UnresolvedTarget = virtual.Clone()
	corrupt.UnresolvedTarget.Name = "Other"
	_, err := ReadEdgeTargetInfo(ctx, graph, &corrupt)
	require.ErrorContains(t, err, "unresolved target fields disagree")
	_, err = ReplaceAndConfirmEdge(ctx, graph, &corrupt, method.ID, "test", basetypes.OriginLSPResolved)
	require.ErrorContains(t, err, "unresolved target fields disagree")
	require.NoError(t, graph.AddEdgeContext(ctx, edge))
	column := edge.SourceCol
	spec := ClaimSpec{
		FromID: caller.ID, NewTargetID: method.ID, Kind: edge.Kind, SourceFile: edge.SourceFile, Line: edge.Line,
		Column: &column, ExactSite: true, CanonicalNamedStub: true,
	}

	missing := spec
	missing.NewTargetID = (basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Missing", IsResolved: true}).NativeNodeID()
	rejected, err := ClaimBestStubCandidateDetailed(ctx, graph, missing, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.Equal(t, ClaimFailureInvalidRequest, rejected.Failure)

	outcome, err := ClaimBestStubCandidateDetailed(ctx, graph, spec, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.Equal(t, ClaimFailureNone, outcome.Failure)
	require.NotNil(t, outcome.Edge)
	require.Equal(t, method.ID, outcome.Edge.To)
	require.Nil(t, outcome.Edge.UnresolvedTarget)
	edges, err := graph.GetOutEdgesContext(ctx, caller.ID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	require.Equal(t, method.ID, edges[0].To)
}

func TestClaimBestStubCandidate_AmbiguousTopScoreReturnsNil(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	callerID := resolvedTestID(basetypes.KindFunction, "main", "main.c")
	g.AddEdge(&basetypes.Edge{From: callerID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "run", IsResolved: false}.ToNodeID(), Kind: basetypes.EdgeCalls, Line: 12})
	g.AddEdge(&basetypes.Edge{From: callerID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: "go", Name: "run", PkgName: "ext", IsResolved: true}.ToNodeID(), Kind: basetypes.EdgeCalls, TargetModuleClass: basetypes.ModuleStandardLibrary, ResolutionState: basetypes.ResolutionExternal, Line: 12})

	claimed, err := ClaimBestStubCandidate(context.Background(), g, ClaimSpec{
		FromID: callerID,
		Kind:   basetypes.EdgeCalls,
		NewTargetID: basetypes.ToNode{
			FilePath:   "func_call.c",
			Name:       "run",
			NodeKind:   basetypes.KindFunction,
			StartLine:  1,
			StartCol:   0,
			PkgName:    "",
			TypeName:   "",
			ArgCount:   nil,
			IsResolved: true,
		}.ToNodeID(),
		Line: 12,
	}, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.Nil(t, claimed)
}

func TestClaimBestStubCandidate_LineMismatchReturnsNil(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	callerID := resolvedTestID(basetypes.KindFunction, "main", "main.c")
	g.AddEdge(&basetypes.Edge{From: callerID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "run", IsResolved: false}.ToNodeID(), Kind: basetypes.EdgeCalls, Line: 20})

	claimed, err := ClaimBestStubCandidate(context.Background(), g, ClaimSpec{
		FromID: callerID,
		Kind:   basetypes.EdgeCalls,
		NewTargetID: basetypes.ToNode{
			FilePath:   "func_call.c",
			Name:       "run",
			NodeKind:   basetypes.KindFunction,
			StartLine:  1,
			StartCol:   0,
			PkgName:    "",
			TypeName:   "",
			ArgCount:   nil,
			IsResolved: true,
		}.ToNodeID(),
		Line: 12,
	}, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.Nil(t, claimed)
}

func TestClaimBestStubCandidate_ExactSiteUsesColumnAndUniqueLineFallback(t *testing.T) {
	t.Parallel()
	callerID := resolvedTestID(basetypes.KindFunction, "main", "main.go")
	stubTarget := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "run", IsResolved: false}.ToNodeID()
	newTarget := resolvedTestID(basetypes.KindFunction, "run", "target.go")
	columnA, columnB := 2, 12

	t.Run("column", func(t *testing.T) {
		g := graph_memory.New()
		first := &basetypes.Edge{From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12, SourceCol: columnA}
		second := &basetypes.Edge{From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12, SourceCol: columnB}
		g.AddEdge(first)
		g.AddEdge(second)
		claimed, err := ClaimBestStubCandidate(context.Background(), g, ClaimSpec{
			FromID: callerID, Kind: basetypes.EdgeCalls, NewTargetID: newTarget,
			SourceFile: "main.go", Line: 12, Column: &columnB, ExactSite: true,
		}, "test", basetypes.OriginLSPResolved)
		require.NoError(t, err)
		require.Same(t, second, claimed)
		require.Equal(t, stubTarget, first.To)
	})

	t.Run("ambiguous line", func(t *testing.T) {
		g := graph_memory.New()
		g.AddEdge(&basetypes.Edge{From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12, SourceCol: columnA})
		g.AddEdge(&basetypes.Edge{From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12, SourceCol: columnB})
		outcome, err := ClaimBestStubCandidateDetailed(context.Background(), g, ClaimSpec{
			FromID: callerID, Kind: basetypes.EdgeCalls, NewTargetID: newTarget,
			SourceFile: "main.go", Line: 12, ExactSite: true,
		}, "test", basetypes.OriginLSPResolved)
		require.NoError(t, err)
		require.Nil(t, outcome.Edge)
		require.Equal(t, ClaimFailureAmbiguousSite, outcome.Failure)
	})

	t.Run("receiver conflict", func(t *testing.T) {
		g := graph_memory.New()
		g.AddEdge(&basetypes.Edge{
			From: callerID, To: stubTarget, Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12,
			Meta: map[string]any{basetypes.MetaReceiverType: "Other"},
		})
		outcome, err := ClaimBestStubCandidateDetailed(context.Background(), g, ClaimSpec{
			FromID: callerID, Kind: basetypes.EdgeCalls, NewTargetID: newTarget,
			SourceFile: "main.go", Line: 12, ExactSite: true, ReceiverType: "Wanted",
		}, "test", basetypes.OriginLSPResolved)
		require.NoError(t, err)
		require.Nil(t, outcome.Edge)
		require.Equal(t, ClaimFailureReceiverConflict, outcome.Failure)
	})
}

func TestClaimBestStubCandidate_CanonicalNamedStubRejectsLegacyTarget(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	callerID := resolvedTestID(basetypes.KindFunction, "main", "main.go")
	g.AddEdge(&basetypes.Edge{From: callerID, To: "UNRS::*.run", Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 12})
	claimed, err := ClaimBestStubCandidate(context.Background(), g, ClaimSpec{
		FromID: callerID, Kind: basetypes.EdgeCalls,
		NewTargetID: resolvedTestID(basetypes.KindFunction, "run", "target.go"),
		SourceFile:  "main.go", Line: 12, ExactSite: true, CanonicalNamedStub: true,
	}, "test", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	require.Nil(t, claimed)
}
