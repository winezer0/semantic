package scip

import (
	"context"
	"testing"

	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
)

// TestScoreSCIPEdgeCandidate_KindConflictKeepsEvidence verifies that a kind conflict does not discard an otherwise viable candidate.
func TestScoreSCIPEdgeCandidate_KindConflictKeepsEvidence(t *testing.T) {
	edge := &basetypes.Edge{
		To:   (basetypes.ToNode{NodeKind: basetypes.KindVariable, Name: "Target", IsResolved: true}).ToNodeID(),
		Line: 8,
	}
	targetID := (basetypes.ToNode{NodeKind: basetypes.KindType, Name: "Target", IsResolved: true}).ToNodeID()

	score, err := scoreSCIPEdgeCandidate(context.Background(), nil, edge, targetID, 8)
	if err != nil {
		t.Fatalf("scoreSCIPEdgeCandidate() error = %v", err)
	}
	if score != 90 {
		t.Fatalf("scoreSCIPEdgeCandidate() = %d, want 90", score)
	}
}

// TestScoreSCIPEdgeCandidate_ExactKindOutranksFamily verifies that exact node kinds receive more evidence than same-family kinds.
func TestScoreSCIPEdgeCandidate_ExactKindOutranksFamily(t *testing.T) {
	targetID := (basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Run", IsResolved: true}).ToNodeID()
	exact := &basetypes.Edge{
		To:   (basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Run", IsResolved: true}).ToNodeID(),
		Line: 8,
	}
	family := &basetypes.Edge{
		To:   (basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Run", IsResolved: true}).ToNodeID(),
		Line: 8,
	}

	exactScore, err := scoreSCIPEdgeCandidate(context.Background(), nil, exact, targetID, 8)
	if err != nil {
		t.Fatalf("exact candidate scoring error = %v", err)
	}
	familyScore, err := scoreSCIPEdgeCandidate(context.Background(), nil, family, targetID, 8)
	if err != nil {
		t.Fatalf("family candidate scoring error = %v", err)
	}
	if exactScore <= familyScore {
		t.Fatalf("exact score = %d, family score = %d; exact kind should win", exactScore, familyScore)
	}
}

func TestScoreSCIPEdgeCandidate_ImportStubUsesLowConfidenceNameFallback(t *testing.T) {
	candidate := &basetypes.Edge{
		To: (basetypes.ToNode{
			NodeKind:   basetypes.KindFunction,
			PkgName:    "example.com/pkg.Run",
			IsResolved: false,
		}).ToNodeID(),
		Line: 8,
	}
	targetID := (basetypes.ToNode{
		NodeKind:   basetypes.KindFunction,
		Name:       "Run",
		PkgName:    "example.com/pkg.Run",
		IsResolved: true,
	}).ToNodeID()

	score, err := scoreSCIPEdgeCandidate(context.Background(), nil, candidate, targetID, 8)
	if err != nil {
		t.Fatalf("scoreSCIPEdgeCandidate() error = %v", err)
	}
	if score != 90 {
		t.Fatalf("scoreSCIPEdgeCandidate() = %d, want 90", score)
	}

	strict := *candidate
	strict.To = (basetypes.ToNode{
		NodeKind:   basetypes.KindFunction,
		Name:       "Run",
		PkgName:    "example.com/pkg.Run",
		IsResolved: false,
	}).ToNodeID()
	strictScore, err := scoreSCIPEdgeCandidate(context.Background(), nil, &strict, targetID, 8)
	if err != nil {
		t.Fatalf("strict scoreSCIPEdgeCandidate() error = %v", err)
	}
	if score >= strictScore {
		t.Fatalf("fallback score = %d, strict score = %d; fallback should be lower", score, strictScore)
	}
}

func TestScoreSCIPEdgeCandidate_ImportStubFallbackRequiresModuleMatch(t *testing.T) {
	candidate := &basetypes.Edge{
		To: (basetypes.ToNode{
			NodeKind:   basetypes.KindFunction,
			PkgName:    "example.com/other.Run",
			IsResolved: false,
		}).ToNodeID(),
		Line: 8,
	}
	targetID := (basetypes.ToNode{
		NodeKind:   basetypes.KindFunction,
		Name:       "Run",
		PkgName:    "example.com/pkg.Run",
		IsResolved: true,
	}).ToNodeID()

	score, err := scoreSCIPEdgeCandidate(context.Background(), nil, candidate, targetID, 8)
	if err != nil {
		t.Fatalf("scoreSCIPEdgeCandidate() error = %v", err)
	}
	if score != 0 {
		t.Fatalf("scoreSCIPEdgeCandidate() = %d, want 0 for different modules", score)
	}
}

// TestClaimSCIPEdge_PrefersExactKind verifies that edge claiming selects the exact-kind candidate over a same-family candidate.
func TestClaimSCIPEdge_PrefersExactKind(t *testing.T) {
	ctx := context.Background()
	g := graph_memory.New()
	fromID := (basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Caller", IsResolved: true}).ToNodeID()
	targetID := (basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Run", IsResolved: true}).ToNodeID()
	g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindMethod, Name: "Run"})

	exactID := (basetypes.ToNode{NodeKind: basetypes.KindMethod, Name: "Run", PkgName: "exact", IsResolved: false}).ToNodeID()
	familyID := (basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Run", PkgName: "family", IsResolved: false}).ToNodeID()
	g.AddEdge(&basetypes.Edge{From: fromID, To: exactID, Kind: basetypes.EdgeCalls, Line: 8, Origin: basetypes.OriginASTInferred})
	g.AddEdge(&basetypes.Edge{From: fromID, To: familyID, Kind: basetypes.EdgeCalls, Line: 8, Origin: basetypes.OriginASTInferred})

	claimed, err := claimSCIPEdge(ctx, g, fromID, targetID, 8, "scip-test")
	if err != nil {
		t.Fatalf("claimSCIPEdge() error = %v", err)
	}
	if claimed == nil || claimed.To != targetID {
		t.Fatalf("claimed edge = %+v, want exact target %q", claimed, targetID)
	}

	edges := testgraph.OutEdges(ctx, g, fromID)
	if len(edges) != 2 {
		t.Fatalf("outgoing edge count = %d, want 2", len(edges))
	}
	foundFamily := false
	for _, edge := range edges {
		if edge.To == familyID {
			foundFamily = true
		}
	}
	if !foundFamily {
		t.Fatalf("same-family candidate %q should remain unchanged", familyID)
	}
}
