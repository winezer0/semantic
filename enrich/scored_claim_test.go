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
