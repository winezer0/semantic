package enrich

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
)

func TestConfirmEdge(t *testing.T) {
	t.Parallel()
	e := &basetypes.Edge{
		From:   resolvedTestID(basetypes.KindFunction, "Foo", "a.go"),
		To:     resolvedTestID(basetypes.KindFunction, "Bar", "b.go"),
		Kind:   basetypes.EdgeCalls,
		Origin: basetypes.OriginASTInferred,
	}

	ConfirmEdge(e, "test-provider")

	assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
	assert.Equal(t, "test-provider", e.Meta[basetypes.MetaSemanticSource])
}

func TestAddSemanticEdgeWithOrigin(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: barID, Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})

	e, err := AddSemanticEdge(context.Background(), g, SemanticEdgeSpec{
		From: fooID, To: barID, Kind: basetypes.EdgeCalls,
		SourceFile: "a.go", Line: 10, Provider: "test", Origin: basetypes.OriginLSPResolved,
		ReceiverType: "Client",
	})
	require.NoError(t, err)

	assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
	assert.Equal(t, "test", e.Meta[basetypes.MetaSemanticSource])
	assert.Equal(t, "Client", e.Meta[basetypes.MetaReceiverType])
	assert.Equal(t, basetypes.OriginLSPResolved, e.Origin)

	// Verify it's in the graph.
	edges := testgraph.OutEdges(context.Background(), g, fooID)
	require.Len(t, edges, 1)
	assert.Equal(t, barID, edges[0].To)
}

// TestAddTypeCandidatePreservesStructuredEvidence verifies the single entry uses structured candidate metadata.
func TestAddTypeCandidatePreservesStructuredEvidence(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	typeID := resolvedTestID(basetypes.KindType, "User", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: typeID, Kind: basetypes.KindType, Name: "User", FilePath: "a.go"})

	edge, err := AddTypeCandidate(context.Background(), g, basetypes.TypeCandidate{
		SourceID: sourceID, Target: basetypes.ToNode{ID: typeID, NodeKind: basetypes.KindType, IsResolved: true},
		Role: basetypes.TypeCandidateValue, Raw: "User", Annotation: basetypes.TypeAnnotationExplicit,
		Evidence:       basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: "lsp", Language: basetypes.LanguageGo},
		Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}, "gopls", basetypes.OriginLSPResolved)

	require.NoError(t, err)
	require.NotNil(t, edge)
	assert.Equal(t, basetypes.EdgeTypeCandidate, edge.Kind)
	assert.Equal(t, "lsp", edge.Meta[basetypes.MetaTypeEvidenceSource])
	assert.Equal(t, string(basetypes.TypeCandidateValue), edge.Meta[basetypes.MetaTypeCandidateRole])
}

// TestAddReturnTypeCandidateUsesCandidateRelation verifies return candidates retain their slot identity.
func TestAddReturnTypeCandidateUsesCandidateRelation(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindFunction, "load", "a.go")
	typeID := resolvedTestID(basetypes.KindType, "User", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindFunction, Name: "load", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: typeID, Kind: basetypes.KindType, Name: "User", FilePath: "a.go"})

	edge, err := AddTypeCandidate(context.Background(), g, basetypes.TypeCandidate{
		SourceID: sourceID, Target: basetypes.ToNode{ID: typeID, NodeKind: basetypes.KindType, IsResolved: true},
		Role: basetypes.TypeCandidateReturn, ReturnPosition: 1,
		Evidence:       basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: "lsp"},
		Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}, "gopls", basetypes.OriginLSPResolved)

	require.NoError(t, err)
	assert.Equal(t, basetypes.EdgeTypeCandidate, edge.Kind)
	assert.Equal(t, 1, edge.Meta[basetypes.MetaReturnPosition])
}

// TestTypeCandidateEndpointValidationRejectsInvalidBatch checks the endpoint facts before mutation.
func TestTypeCandidateEndpointValidationRejectsInvalidBatch(t *testing.T) {
	ctx := t.Context()
	g := graph_memory.New()
	source := &basetypes.Node{Kind: basetypes.KindVariable, Name: "value"}
	target := &basetypes.Node{Kind: basetypes.KindType, Name: "Item"}
	source.ID = source.IdentityTarget().NativeNodeID()
	target.ID = target.IdentityTarget().NativeNodeID()
	require.NoError(t, g.AddBatchContext(ctx, []*basetypes.Node{source, target}, nil))
	valid := basetypes.TypeCandidate{
		SourceID: source.ID, Target: target.IdentityTarget(), Role: basetypes.TypeCandidateValue,
		Evidence:       basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: basetypes.TypeEvidenceSourceGoTypes},
		Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}
	t.Run("missing source", func(t *testing.T) {
		invalid := valid
		invalid.SourceID = "ABSENT"
		_, err := AddTypeCandidates(ctx, g, []basetypes.TypeCandidate{valid, invalid}, "provider", basetypes.OriginLSPResolved)
		require.ErrorContains(t, err, "type candidate source")
		require.Empty(t, testgraph.OutEdges(ctx, g, source.ID))
	})
	t.Run("wrong target kind", func(t *testing.T) {
		invalid := valid
		invalid.Target.NodeKind = basetypes.KindInterface
		_, err := AddTypeCandidates(ctx, g, []basetypes.TypeCandidate{valid, invalid}, "provider", basetypes.OriginLSPResolved)
		require.ErrorContains(t, err, "want \"interface\"")
		require.Empty(t, testgraph.OutEdges(ctx, g, source.ID))
	})
	t.Run("mismatched unresolved identity", func(t *testing.T) {
		invalid := valid
		invalid.Classification.State = basetypes.ResolutionUnresolved
		invalid.Target.IsResolved = false
		_, err := AddTypeCandidate(ctx, g, invalid, "provider", basetypes.OriginLSPResolved)
		require.ErrorContains(t, err, "disagrees with its identity fields")
		require.Empty(t, testgraph.OutEdges(ctx, g, source.ID))
	})
}

// TestAddTypeCandidatesIsBoundedDeterministicAndIdempotent verifies canonical batch admission.
func TestAddTypeCandidatesIsBoundedDeterministicAndIdempotent(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	candidates := make([]basetypes.TypeCandidate, 0, 10)
	for index := 9; index >= 0; index-- {
		name := fmt.Sprintf("Type%02d", index)
		targetID := resolvedTestID(basetypes.KindType, name, "types.go")
		g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindType, Name: name, FilePath: "types.go"})
		candidates = append(candidates, basetypes.TypeCandidate{
			SourceID: sourceID, Target: basetypes.ToNode{ID: targetID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
			Evidence: basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: "go_types"}, Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
		})
	}
	first, err := AddTypeCandidates(context.Background(), g, candidates, "go/types", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, first.Added)
	assert.Equal(t, 2, first.Rejected)
	require.Len(t, first.Capacity, 1)
	assert.Equal(t, 10, first.Capacity[0].OriginalCount)
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, first.Capacity[0].RetainedCount)
	assert.True(t, first.Capacity[0].Overflowed)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	require.Len(t, edges, basetypes.MaxTypeCandidatesPerProviderSlot)
	wantTargets := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		wantTargets = append(wantTargets, candidate.TargetID())
	}
	sort.Strings(wantTargets)
	targets := make([]string, 0, len(edges))
	for _, edge := range edges {
		targets = append(targets, edge.To)
	}
	assert.ElementsMatch(t, wantTargets[:basetypes.MaxTypeCandidatesPerProviderSlot], targets)

	second, err := AddTypeCandidates(context.Background(), g, candidates, "go/types", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Zero(t, second.Added)
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, second.Existing)
	assert.Equal(t, 2, second.Rejected)
	require.Len(t, second.Capacity, 1)
	assert.Equal(t, first.Capacity[0], second.Capacity[0])
}

// TestAddTypeCandidatesMergesProviderEvidence verifies providers share one logical edge.
func TestAddTypeCandidatesMergesProviderEvidence(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	targetID := resolvedTestID(basetypes.KindType, "User", "types.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindType, Name: "User", FilePath: "types.go"})
	candidate := basetypes.TypeCandidate{
		SourceID: sourceID, Target: basetypes.ToNode{ID: targetID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
		Evidence: basetypes.TypeEvidence{Level: basetypes.TypeEvidenceSemantic, Source: "semantic"}, Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}
	first, err := AddTypeCandidates(context.Background(), g, []basetypes.TypeCandidate{candidate}, "provider-b", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	second, err := AddTypeCandidates(context.Background(), g, []basetypes.TypeCandidate{candidate}, "provider-a", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Equal(t, 1, first.Added)
	assert.Equal(t, 1, second.Existing)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	require.Len(t, edges, 1)
	assert.Equal(t, "provider-a", edges[0].Meta[basetypes.MetaSemanticSource])
	assert.Equal(t, []string{"provider-a", "provider-b"}, edges[0].Meta[basetypes.MetaSemanticSources])
}

// TestAddTypeCandidatesKeepsStrongEvidenceBeforeLimit verifies bounded admission preserves strong evidence.
func TestAddTypeCandidatesKeepsStrongEvidenceBeforeLimit(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	candidates := make([]basetypes.TypeCandidate, 0, basetypes.MaxTypeCandidatesPerProviderSlot+1)
	for index := 0; index < basetypes.MaxTypeCandidatesPerProviderSlot; index++ {
		name := fmt.Sprintf("Type%02d", index)
		targetID := resolvedTestID(basetypes.KindType, name, "types.go")
		g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindType, Name: name, FilePath: "types.go"})
		candidates = append(candidates, basetypes.TypeCandidate{
			SourceID: sourceID, Target: basetypes.ToNode{ID: targetID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
			Evidence: basetypes.TypeEvidence{Level: basetypes.TypeEvidenceTextual, Source: "textual"}, Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
		})
	}
	strongID := resolvedTestID(basetypes.KindType, "ZStrong", "types.go")
	g.AddNode(&basetypes.Node{ID: strongID, Kind: basetypes.KindType, Name: "ZStrong", FilePath: "types.go"})
	candidates = append(candidates, basetypes.TypeCandidate{
		SourceID: sourceID, Target: basetypes.ToNode{ID: strongID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
		Evidence: basetypes.TypeEvidence{Level: basetypes.TypeEvidenceDeclared, Source: "ast_annotation"}, Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	})

	result, err := AddTypeCandidates(context.Background(), g, candidates, "provider", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, result.Added)
	assert.Equal(t, 1, result.Rejected)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	foundStrong := false
	for _, edge := range edges {
		foundStrong = foundStrong || edge.To == strongID
	}
	assert.True(t, foundStrong, "strong candidate must survive bounded admission")
}

// TestAddTypeCandidatesUpgradesDuplicateEvidence verifies a logical duplicate retains its strongest evidence.
func TestAddTypeCandidatesUpgradesDuplicateEvidence(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	targetID := resolvedTestID(basetypes.KindType, "User", "types.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindType, Name: "User", FilePath: "types.go"})
	base := basetypes.TypeCandidate{
		SourceID: sourceID, Target: basetypes.ToNode{ID: targetID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
		Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
	}
	weak := base
	weak.Raw = "possible User"
	weak.Annotation = basetypes.TypeAnnotationAbsent
	weak.Evidence = basetypes.TypeEvidence{Level: basetypes.TypeEvidenceTextual, Source: "textual"}
	weak.Reason = basetypes.TypeDecisionMissingAnnotation
	strong := base
	strong.Raw = "User"
	strong.Annotation = basetypes.TypeAnnotationExplicit
	strong.Evidence = basetypes.TypeEvidence{Level: basetypes.TypeEvidenceDeclared, Source: "ast_annotation"}
	strong.Classification = basetypes.TargetClassification{
		ModuleClass: basetypes.ModuleLocalProject, State: basetypes.ResolutionResolved,
		Relation: basetypes.RelationSameProject, Evidence: basetypes.EvidenceLexicalScope, Boundary: basetypes.CallBoundaryHTTP,
	}

	_, err := AddTypeCandidates(context.Background(), g, []basetypes.TypeCandidate{weak}, "provider", basetypes.OriginTextMatched)
	require.NoError(t, err)
	result, err := AddTypeCandidates(context.Background(), g, []basetypes.TypeCandidate{strong}, "provider", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Existing)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	require.Len(t, edges, 1)
	assert.Equal(t, string(basetypes.TypeEvidenceDeclared), edges[0].Meta[basetypes.MetaTypeEvidence])
	assert.Equal(t, "ast_annotation", edges[0].Meta[basetypes.MetaTypeEvidenceSource])
	assert.Equal(t, "User", edges[0].Meta[basetypes.MetaDeclaredType])
	assert.Equal(t, string(basetypes.TypeAnnotationExplicit), edges[0].Meta[basetypes.MetaTypeAnnotationState])
	assert.NotContains(t, edges[0].Meta, basetypes.MetaTypeDecisionReason)
	assert.Equal(t, basetypes.ModuleLocalProject, edges[0].TargetModuleClass)
	assert.Equal(t, basetypes.ResolutionResolved, edges[0].ResolutionState)
	assert.Equal(t, basetypes.RelationSameProject, edges[0].TargetRelation)
	assert.Equal(t, basetypes.EvidenceLexicalScope, edges[0].ResolutionEvidence)
	assert.Equal(t, basetypes.CallBoundaryHTTP, edges[0].CallBoundaryKind)
}

// TestAddTypeCandidateEvictsWeakPersistedEvidence verifies incremental writes preserve the strongest bounded set.
func TestAddTypeCandidateEvictsWeakPersistedEvidence(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	weak := makeTypeCandidates(g, typeCandidateFixture{sourceID: sourceID, prefix: "Weak", count: basetypes.MaxTypeCandidatesPerProviderSlot, level: basetypes.TypeEvidenceTextual, evidenceSource: "textual"})
	first, err := AddTypeCandidates(context.Background(), g, weak, "provider", basetypes.OriginTextMatched)
	require.NoError(t, err)
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, first.Added)
	strong := makeTypeCandidates(g, typeCandidateFixture{sourceID: sourceID, prefix: "Strong", count: 1, level: basetypes.TypeEvidenceDeclared, evidenceSource: "ast_annotation"})[0]
	edge, err := AddTypeCandidate(context.Background(), g, strong, "provider", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	assert.Equal(t, strong.TargetID(), edge.To)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	require.Len(t, edges, basetypes.MaxTypeCandidatesPerProviderSlot)
	assert.True(t, edgeHasSemanticProvider(edge, "provider"))
	sort.Slice(weak, func(i, j int) bool { return weak[i].TargetID() < weak[j].TargetID() })
	rejected := weak[len(weak)-1]
	_, err = AddTypeCandidate(context.Background(), g, rejected, "provider", basetypes.OriginTextMatched)
	assert.True(t, errors.Is(err, ErrTypeCandidateLimit))
	assert.Len(t, testgraph.OutEdges(context.Background(), g, sourceID), basetypes.MaxTypeCandidatesPerProviderSlot)
}

// TestAddTypeCandidateEvictsOnlyCurrentProvider verifies shared evidence survives provider-local admission.
func TestAddTypeCandidateEvictsOnlyCurrentProvider(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	sourceID := resolvedTestID(basetypes.KindVariable, "value", "a.go")
	g.AddNode(&basetypes.Node{ID: sourceID, Kind: basetypes.KindVariable, Name: "value", FilePath: "a.go"})
	weak := makeTypeCandidates(g, typeCandidateFixture{sourceID: sourceID, prefix: "Weak", count: basetypes.MaxTypeCandidatesPerProviderSlot, level: basetypes.TypeEvidenceTextual, evidenceSource: "textual"})
	sort.Slice(weak, func(i, j int) bool { return weak[i].TargetID() < weak[j].TargetID() })
	_, err := AddTypeCandidates(context.Background(), g, []basetypes.TypeCandidate{weak[len(weak)-1]}, "provider-b", basetypes.OriginTextMatched)
	require.NoError(t, err)
	_, err = AddTypeCandidates(context.Background(), g, weak, "provider-a", basetypes.OriginTextMatched)
	require.NoError(t, err)
	strong := makeTypeCandidates(g, typeCandidateFixture{sourceID: sourceID, prefix: "Strong", count: 1, level: basetypes.TypeEvidenceDeclared, evidenceSource: "ast_annotation"})[0]
	_, err = AddTypeCandidate(context.Background(), g, strong, "provider-a", basetypes.OriginLSPResolved)
	require.NoError(t, err)
	edges := testgraph.OutEdges(context.Background(), g, sourceID)
	providerACount := 0
	sharedWeakSurvived := false
	for _, edge := range edges {
		if edgeHasSemanticProvider(edge, "provider-a") {
			providerACount++
		}
		if edge.To == weak[len(weak)-1].TargetID() {
			sharedWeakSurvived = edgeHasSemanticProvider(edge, "provider-b") && !edgeHasSemanticProvider(edge, "provider-a")
		}
	}
	assert.Equal(t, basetypes.MaxTypeCandidatesPerProviderSlot, providerACount)
	assert.True(t, sharedWeakSurvived)
}

type typeCandidateFixture struct {
	sourceID       string
	prefix         string
	count          int
	level          basetypes.TypeEvidenceLevel
	evidenceSource string
}

// makeTypeCandidates creates deterministic isolated candidates for admission tests.
func makeTypeCandidates(g *graph_memory.MemoryStore, fixture typeCandidateFixture) []basetypes.TypeCandidate {
	result := make([]basetypes.TypeCandidate, 0, fixture.count)
	for index := 0; index < fixture.count; index++ {
		name := fmt.Sprintf("%s%02d", fixture.prefix, index)
		targetID := resolvedTestID(basetypes.KindType, name, "types.go")
		g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindType, Name: name, FilePath: "types.go"})
		result = append(result, basetypes.TypeCandidate{
			SourceID: fixture.sourceID, Target: basetypes.ToNode{ID: targetID, NodeKind: basetypes.KindType, IsResolved: true}, Role: basetypes.TypeCandidateValue,
			Evidence: basetypes.TypeEvidence{Level: fixture.level, Source: fixture.evidenceSource}, Classification: basetypes.TargetClassification{State: basetypes.ResolutionResolved},
		})
	}
	return result
}

// TestAddSemanticReferenceCarriesTypeContext verifies fallback references remain explainable.
func TestAddSemanticReferenceCarriesTypeContext(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	typeID := resolvedTestID(basetypes.KindType, "Type", "b.go")
	handlerID := resolvedTestID(basetypes.KindFunction, "handler", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: typeID, Kind: basetypes.KindType, Name: "Type", FilePath: "b.go"})
	g.AddNode(&basetypes.Node{ID: handlerID, Kind: basetypes.KindFunction, Name: "handler", FilePath: "b.go"})

	e, err := AddSemanticEdge(context.Background(), g, SemanticEdgeSpec{
		From: fooID, To: typeID, Kind: basetypes.EdgeReferences,
		SourceFile: "a.go", Line: 10, Provider: "test", Origin: basetypes.OriginLSPResolved,
	})

	require.NoError(t, err)
	require.NotNil(t, e)
	assert.Equal(t, basetypes.RefContextType, e.Meta[basetypes.MetaRefContext])
	callback, err := AddSemanticEdge(context.Background(), g, SemanticEdgeSpec{
		From: fooID, To: handlerID, Kind: basetypes.EdgeReferences,
		SourceFile: "a.go", Line: 11, Provider: "test", Origin: basetypes.OriginLSPResolved,
	})
	require.NoError(t, err)
	require.NotNil(t, callback)
	assert.Equal(t, basetypes.RefContextCallback, callback.Meta[basetypes.MetaRefContext])
}

// TestAddSemanticEdgeWithOriginRejectsInvalidInput verifies explicit provenance validation.
func TestAddSemanticEdgeWithOriginRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	tests := []struct {
		name   string
		graph  graph_memory.ContextStore
		origin string
	}{
		{name: "nil store", graph: nil, origin: basetypes.OriginLSPResolved},
		{name: "empty origin", graph: g, origin: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			edge, err := AddSemanticEdge(context.Background(), test.graph, SemanticEdgeSpec{
				From: "a", To: "b", Kind: basetypes.EdgeCalls,
				SourceFile: "a.go", Line: 1, Provider: "test", Origin: test.origin,
			})
			assert.Nil(t, edge)
			assert.Error(t, err)
		})
	}
}

// TestAddSemanticEdgeReportsRejectionAndStorageErrors verifies distinct failure causes.
func TestAddSemanticEdgeReportsRejectionAndStorageErrors(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	spec := SemanticEdgeSpec{
		From: "a", To: (basetypes.ToNode{Name: "b", NodeKind: basetypes.KindFunction}).InitToNodeID(), Kind: basetypes.EdgeCalls,
		SourceFile: "a.go", Line: 1, Provider: "test", Origin: basetypes.OriginLSPResolved,
	}
	edge, err := AddSemanticEdge(context.Background(), g, spec)
	assert.Nil(t, edge)
	assert.ErrorIs(t, err, ErrUnresolvedSemanticTarget)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	spec.To = "b"
	edge, err = AddSemanticEdge(ctx, g, spec)
	assert.Nil(t, edge)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestFindMatchingEdge(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: barID, Kind: basetypes.KindFunction, Name: "Bar", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: fooID, To: barID, Kind: basetypes.EdgeCalls})

	found, _ := FindMatchingEdge(context.Background(), g, fooID, barID, basetypes.EdgeCalls)
	assert.NotNil(t, found)

	notFound, _ := FindMatchingEdge(context.Background(), g, fooID, barID, basetypes.EdgeReferences)
	assert.Nil(t, notFound)
}

// TestFindMatchingEdgeAtDistinguishesOccurrences verifies location-sensitive edge lookup.
func TestFindMatchingEdgeAtDistinguishesOccurrences(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	for _, location := range []struct{ line, column int }{{10, 0}, {20, 3}, {20, 9}} {
		require.NoError(t, g.AddEdgeContext(context.Background(), &basetypes.Edge{
			From: fooID, To: barID, Kind: basetypes.EdgeCalls, SourceFile: "a.go",
			Line: location.line, SourceCol: location.column,
		}))
	}
	column := 9
	found, err := FindMatchingEdgeAt(context.Background(), g, EdgeLocationMatch{
		From: fooID, To: barID, Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 20, SourceCol: &column,
	})
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, 20, found.Line)
	assert.Equal(t, 9, found.SourceCol)
}

// TestRemoveEdgeExactPreservesSiblingOccurrence verifies exact deletion keeps another location.
func TestRemoveEdgeExactPreservesSiblingOccurrence(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	barID := resolvedTestID(basetypes.KindFunction, "Bar", "b.go")
	first := &basetypes.Edge{From: fooID, To: barID, Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 10}
	second := &basetypes.Edge{From: fooID, To: barID, Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 20}
	require.NoError(t, g.AddEdgeContext(context.Background(), first))
	require.NoError(t, g.AddEdgeContext(context.Background(), second))
	removed, err := RemoveEdgeExact(context.Background(), g, first)
	require.NoError(t, err)
	assert.True(t, removed)
	edges, err := g.GetOutEdgesContext(context.Background(), fooID)
	require.NoError(t, err)
	require.Len(t, edges, 1)
	assert.Equal(t, basetypes.EdgeKeyOf(second), basetypes.EdgeKeyOf(edges[0]))
}

func TestReplaceSemanticEdgeSupportsOneToManyAtomically(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	old := &basetypes.Edge{From: "source", To: "stub", Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 7, SourceCol: 4}
	require.NoError(t, g.AddEdgeContext(context.Background(), old))
	column := 4
	replacement, err := ReplaceSemanticEdge(context.Background(), g, old, []SemanticEdgeSpec{
		{From: "source", To: "target-a", Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 7, SourceCol: &column, Provider: "test", Origin: basetypes.OriginLSPResolved},
		{From: "source", To: "target-b", Kind: basetypes.EdgeCalls, SourceFile: "a.go", Line: 7, SourceCol: &column, Provider: "test", Origin: basetypes.OriginLSPResolved},
	})
	require.NoError(t, err)
	require.Len(t, replacement.Edges, 2)
	assert.Equal(t, 2, replacement.Added)
	assert.Zero(t, replacement.Updated)
	stored, err := g.GetOutEdgesContext(context.Background(), "source")
	require.NoError(t, err)
	require.Len(t, stored, 2)
	assert.Equal(t, 4, stored[0].SourceCol)
}

func TestReplaceSemanticEdgePreservesOldEdgeOnValidationFailure(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	old := &basetypes.Edge{From: "source", To: "stub", Kind: basetypes.EdgeCalls}
	require.NoError(t, g.AddEdgeContext(context.Background(), old))
	_, err := ReplaceSemanticEdge(context.Background(), g, old, []SemanticEdgeSpec{{
		From: "source", To: "", Kind: basetypes.EdgeCalls, Provider: "test", Origin: basetypes.OriginLSPResolved,
	}})
	require.ErrorIs(t, err, ErrInvalidSemanticEdge)
	stored, readErr := g.GetOutEdgesContext(context.Background(), "source")
	require.NoError(t, readErr)
	require.Len(t, stored, 1)
	assert.Equal(t, "stub", stored[0].To)
}

func TestFindMatchingEdgeByKinds(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fooID := resolvedTestID(basetypes.KindFunction, "Foo", "a.go")
	valueID := resolvedTestID(basetypes.KindVariable, "Value", "b.go")
	g.AddNode(&basetypes.Node{ID: fooID, Kind: basetypes.KindFunction, Name: "Foo", FilePath: "a.go"})
	g.AddNode(&basetypes.Node{ID: valueID, Kind: basetypes.KindVariable, Name: "Value", FilePath: "b.go"})
	g.AddEdge(&basetypes.Edge{From: fooID, To: valueID, Kind: basetypes.EdgeReads})

	found, err := FindMatchingEdgeByKinds(context.Background(), g, fooID, valueID, []basetypes.EdgeKind{
		basetypes.EdgeReferences, basetypes.EdgeReads,
	})
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, basetypes.EdgeReads, found.Kind)
}

func TestEnrichNodeMeta(t *testing.T) {
	t.Parallel()
	n := &basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Foo", "a.go"), Kind: basetypes.KindFunction, Name: "Foo"}

	EnrichNodeMeta(n, basetypes.MetaSemanticType, "func() error", "test")

	assert.Equal(t, "func() error", n.Meta[basetypes.MetaSemanticType])
	assert.Equal(t, "test", n.Meta[basetypes.MetaSemanticSource])
}

func TestNodesByLanguage(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Foo", "a.go"), Kind: basetypes.KindFunction, Name: "Foo", Language: "go"})
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Bar", "b.ts"), Kind: basetypes.KindFunction, Name: "Bar", Language: "typescript"})
	g.AddNode(&basetypes.Node{ID: resolvedTestID(basetypes.KindFunction, "Baz", "c.go"), Kind: basetypes.KindFunction, Name: "Baz", Language: "go"})

	goNodes, _ := NodesByLanguage(context.Background(), g, "go")
	assert.Len(t, goNodes, 2)

	tsNodes, _ := NodesByLanguage(context.Background(), g, "typescript")
	assert.Len(t, tsNodes, 1)
}

func resolvedTestID(kind basetypes.NodeKind, name, filePath string) string {
	return testgraph.ResolvedNodeID(kind, name, filePath, "")
}
