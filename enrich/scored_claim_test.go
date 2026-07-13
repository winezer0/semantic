package enrich

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/codeindex/graph/graph_memory"
	"github.com/winezer0/parser/basetypes"
)

func TestClaimBestStubCandidate_UniqueHighestScore(t *testing.T) {
	g := graph_memory.New()
	stubTarget := basetypes.MakeToNodeUNRESOLVED("run").EncodeToNode()
	g.AddEdge(&basetypes.Edge{From: "main.c::main", To: stubTarget, Kind: basetypes.EdgeCalls, Line: 12})
	g.AddEdge(&basetypes.Edge{From: "main.c::main", To: basetypes.MakeToNodeUNRESOLVED("other").EncodeToNode(), Kind: basetypes.EdgeCalls, Line: 12})

	newTarget := basetypes.BuildNodeID("func_call.c", 1, 0, basetypes.KindFunction, "run", "", "", nil)

	claimed := ClaimBestStubCandidate(g, ClaimSpec{
		FromID:      "main.c::main",
		Kind:        basetypes.EdgeCalls,
		NewTargetID: newTarget,
		Line:        12,
	})
	require.NotNil(t, claimed)
	require.Equal(t, newTarget, claimed.To)
}

func TestClaimBestStubCandidate_AmbiguousTopScoreReturnsNil(t *testing.T) {
	g := graph_memory.New()
	g.AddEdge(&basetypes.Edge{From: "main.c::main", To: basetypes.MakeToNodeUNRESOLVED("run").EncodeToNode(), Kind: basetypes.EdgeCalls, Line: 12})
	g.AddEdge(&basetypes.Edge{From: "main.c::main", To: basetypes.MakeToNodeBASE("go", "run", "ext").ToString(), Kind: basetypes.EdgeCalls, Line: 12})

	claimed := ClaimBestStubCandidate(g, ClaimSpec{
		FromID:      "main.c::main",
		Kind:        basetypes.EdgeCalls,
		NewTargetID: basetypes.BuildNodeID("func_call.c", 1, 0, basetypes.KindFunction, "run", "", "", nil),
		Line:        12,
	})
	require.Nil(t, claimed)
}

func TestClaimBestStubCandidate_LineMismatchReturnsNil(t *testing.T) {
	g := graph_memory.New()
	g.AddEdge(&basetypes.Edge{From: "main.c::main", To: basetypes.MakeToNodeUNRESOLVED("run").EncodeToNode(), Kind: basetypes.EdgeCalls, Line: 20})

	claimed := ClaimBestStubCandidate(g, ClaimSpec{
		FromID:      "main.c::main",
		Kind:        basetypes.EdgeCalls,
		NewTargetID: basetypes.BuildNodeID("func_call.c", 1, 0, basetypes.KindFunction, "run", "", "", nil),
		Line:        12,
	})
	require.Nil(t, claimed)
}
