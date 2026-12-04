package scip

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/scipclient"
	"github.com/winezer0/semantic/testgraph"
)

func TestSCIPProtobufRoundTrip(t *testing.T) {
	t.Parallel()
	index := &scipclient.SCIPIndex{
		Documents: []scipclient.SCIPDocument{
			{
				RelativePath: "main.go",
				Occurrences: []scipclient.SCIPOccurrence{
					{
						Range:       []int32{9, 5, 9, 9}, // line 10 (0-indexed=9), col 5-9
						Symbol:      "scip-go gomod example.com v1.0.0 main.Foo().",
						SymbolRoles: 1, // Definition
					},
					{
						Range:       []int32{14, 2, 14, 5},
						Symbol:      "scip-go gomod example.com v1.0.0 main.Bar().",
						SymbolRoles: 0, // Reference
					},
				},
				Symbols: []scipclient.SCIPSymbolInfo{
					{
						Symbol:        "scip-go gomod example.com v1.0.0 main.Foo().",
						Documentation: []string{"func Foo() error"},
					},
				},
			},
		},
	}
	// Encode to protobuf.
	data := encodeSCIPForTesting(index)
	require.NotEmpty(t, data)
	// Decode back.
	decoded, err := scipclient.DecodeSCIPProtobuf(data)
	require.NoError(t, err)
	require.Len(t, decoded.Documents, 1)
	doc := decoded.Documents[0]
	assert.Equal(t, "main.go", doc.RelativePath)
	require.Len(t, doc.Occurrences, 2)
	// Check definition.
	assert.Equal(t, int32(9), doc.Occurrences[0].Range[0])
	assert.True(t, doc.Occurrences[0].IsDefinition())
	assert.Equal(t, 10, doc.Occurrences[0].StartLine()) // 0-indexed → 1-indexed
	// Check reference.
	assert.False(t, doc.Occurrences[1].IsDefinition())
	// Check symbol info.
	require.Len(t, doc.Symbols, 1)
	assert.Contains(t, doc.Symbols[0].Documentation[0], "func Foo()")
}
func TestSCIPJSONParsing(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	jsonFile := filepath.Join(tmpDir, "index.scip")
	jsonData := `{
		"documents": [
			{
				"relative_path": "pkg/handler.go",
				"occurrences": [
					{"range": [4, 5, 4, 11], "symbol": "pkg.Handle()", "symbol_roles": 1},
					{"range": [10, 2, 10, 8], "symbol": "pkg.Handle()", "symbol_roles": 0}
				],
				"symbols": [
					{
						"symbol": "pkg.Handle()",
						"documentation": ["func Handle(w http.ResponseWriter, r *http.Request)"],
						"relationships": [
							{"symbol": "http.Handler", "is_implementation": true}
						]
					}
				]
			}
		]
	}`
	require.NoError(t, os.WriteFile(jsonFile, []byte(jsonData), 0644))
	index, err := scipclient.ParseSCIPFile(jsonFile)
	require.NoError(t, err)
	require.Len(t, index.Documents, 1)
	doc := index.Documents[0]
	assert.Equal(t, "pkg/handler.go", doc.RelativePath)
	require.Len(t, doc.Occurrences, 2)
	require.Len(t, doc.Symbols, 1)
	require.Len(t, doc.Symbols[0].Relationships, 1)
	assert.True(t, doc.Symbols[0].Relationships[0].IsImplementation)
}
func TestEnrichFromIndex(t *testing.T) {
	t.Parallel()
	var logger *slog.Logger
	p := NewProvider("scip-go", nil, []string{"go"}, 120, logger)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Foo", "main.go"), Kind: basetypes.KindFunction, Name: "Foo",
		FilePath: "main.go", StartLine: 10, EndLine: 20, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Bar", "main.go"), Kind: basetypes.KindFunction, Name: "Bar",
		FilePath: "main.go", StartLine: 22, EndLine: 30, Language: "go",
	})
	// Add an INFERRED edge.
	g.AddEdge(&basetypes.Edge{
		From: scipTestNodeID(basetypes.KindFunction, "Bar", "main.go"), To: scipTestNodeID(basetypes.KindFunction, "Foo", "main.go"), Kind: basetypes.EdgeCalls,
		Origin: basetypes.OriginASTInferred,
	})
	// Create a SCIP index confirming this call.
	index := &scipclient.SCIPIndex{
		Documents: []scipclient.SCIPDocument{
			{
				RelativePath: "main.go",
				Occurrences: []scipclient.SCIPOccurrence{
					{
						Range:       []int32{9, 5, 9, 8}, // line 10 (Foo definition)
						Symbol:      "main.Foo()",
						SymbolRoles: 1, // Definition
					},
					{
						Range:       []int32{21, 5, 21, 8}, // line 22 (Bar definition)
						Symbol:      "main.Bar()",
						SymbolRoles: 1, // Definition
					},
					{
						Range:       []int32{24, 2, 24, 5}, // line 25 (call to Foo from Bar)
						Symbol:      "main.Foo()",
						SymbolRoles: 0, // Reference
					},
				},
				Symbols: []scipclient.SCIPSymbolInfo{
					{
						Symbol:        "main.Foo()",
						Documentation: []string{"func Foo() error"},
					},
				},
			},
		},
	}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	// Verify: Foo covered by SCIP (definition + type), Bar covered by SCIP (definition).
	require.Equal(t, 2, result.SymbolsCovered, "Foo and Bar definitions must be covered")
	// INFERRED Bar→Foo edge should be confirmed by SCIP (Foo reference is inside Bar's function body).
	require.Equal(t, 1, result.EdgesConfirmed, "the INFERRED Bar→Foo edge must be confirmed")
	// Verify the edge has been confirmed.
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "Bar", "main.go"))
	require.NotEmpty(t, edges)
	for _, e := range edges {
		if e.To == scipTestNodeID(basetypes.KindFunction, "Foo", "main.go") && e.Kind == basetypes.EdgeCalls {
			assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
		}
	}
}

// TestEnrichFromIndex_DefinitionsOnly verifies the C#/.NET coverage fast path:
// definitions are mapped (coverage stats), but the reference pass is skipped, so no edges are confirmed or added.
func TestEnrichFromIndex_DefinitionsOnly(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-dotnet", nil, []string{"csharp"}, 120, nil).
		WithDefinitionsOnly()
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindMethod, "Foo", "M.cs"), Kind: basetypes.KindMethod, Name: "Foo",
		FilePath: "M.cs", StartLine: 10, EndLine: 20, Language: "csharp",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindMethod, "Bar", "M.cs"), Kind: basetypes.KindMethod, Name: "Bar",
		FilePath: "M.cs", StartLine: 22, EndLine: 30, Language: "csharp",
	})
	g.AddEdge(&basetypes.Edge{
		From: scipTestNodeID(basetypes.KindMethod, "Bar", "M.cs"), To: scipTestNodeID(basetypes.KindMethod, "Foo", "M.cs"), Kind: basetypes.EdgeCalls,
		Origin: basetypes.OriginASTInferred,
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "M.cs",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{9, 5, 9, 8}, Symbol: "M.Foo()", SymbolRoles: 1},
			{Range: []int32{21, 5, 21, 8}, Symbol: "M.Bar()", SymbolRoles: 1},
			{Range: []int32{24, 2, 24, 5}, Symbol: "M.Foo()", SymbolRoles: 0}, // reference
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	// Definitions must still be mapped (coverage stats).
	require.Equal(t, 2, result.SymbolsCovered, "definitions must still be mapped")
	assert.Equal(t, 0, result.EdgesConfirmed, "reference pass must be skipped")
	assert.Equal(t, 0, result.EdgesAdded, "reference pass must be skipped")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindMethod, "Bar", "M.cs"))
	require.NotEmpty(t, edges)
	assert.Equal(t, basetypes.OriginASTInferred, edges[0].Origin, "INFERRED edge must stay unconfirmed")
}

// TestEnrichFromIndex_CallsEdgeConfirmation verifies that SCIP confirms calls edges via exact line matching.
func TestEnrichFromIndex_CallsEdgeConfirmation(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"), Kind: basetypes.KindFunction, Name: "Caller",
		FilePath: "main.go", StartLine: 5, EndLine: 15, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Target", "main.go"), Kind: basetypes.KindFunction, Name: "Target",
		FilePath: "main.go", StartLine: 17, EndLine: 25, Language: "go",
	})
	g.AddEdge(&basetypes.Edge{
		From: scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"), To: scipTestNodeID(basetypes.KindFunction, "Target", "main.go"), Kind: basetypes.EdgeCalls,
		Line: 8, Origin: basetypes.OriginASTInferred,
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 6}, Symbol: "main.Caller()", SymbolRoles: 1},   // line 5 definition
			{Range: []int32{16, 0, 16, 6}, Symbol: "main.Target()", SymbolRoles: 1}, // line 17 definition
			{Range: []int32{7, 0, 7, 6}, Symbol: "main.Target()", SymbolRoles: 0},   // line 8 call site
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered, "both function definitions must be covered")
	require.Equal(t, 1, result.EdgesConfirmed, "the INFERRED calls edge must be confirmed")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"))
	require.NotEmpty(t, edges)
	for _, e := range edges {
		if e.To == scipTestNodeID(basetypes.KindFunction, "Target", "main.go") && e.Kind == basetypes.EdgeCalls {
			assert.Equal(t, 1.0, basetypes.OriginScore(e.Origin))
			assert.Equal(t, basetypes.OriginLSPResolved, e.Origin)
			assert.Equal(t, "scip-go", e.Meta[basetypes.MetaSemanticSource])
		}
	}
}

// TestEnrichFromIndex_ImplementsRelationship verifies that SCIP generates implements edges via relationships.
func TestEnrichFromIndex_ImplementsRelationship(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindInterface, "MyInterface", "main.go"), Kind: basetypes.KindInterface, Name: "MyInterface",
		FilePath: "main.go", StartLine: 5, EndLine: 10, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindType, "MyStruct", "main.go"), Kind: basetypes.KindType, Name: "MyStruct",
		FilePath: "main.go", StartLine: 12, EndLine: 20, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 12}, Symbol: "main.MyInterface", SymbolRoles: 1}, // line 5
			{Range: []int32{11, 0, 11, 9}, Symbol: "main.MyStruct", SymbolRoles: 1},   // line 12
		},
		Symbols: []scipclient.SCIPSymbolInfo{
			{
				Symbol:        "main.MyStruct",
				Documentation: []string{"type MyStruct struct{}"},
				Relationships: []scipclient.SCIPRelationship{
					{Symbol: "main.MyInterface", IsImplementation: true},
				},
			},
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 1, result.EdgesAdded, "implements edge must be added")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindType, "MyStruct", "main.go"))
	require.NotEmpty(t, edges)
	found := false
	for _, e := range edges {
		if e.To == scipTestNodeID(basetypes.KindInterface, "MyInterface", "main.go") && e.Kind == basetypes.EdgeImplements {
			found = true
			assert.Equal(t, basetypes.OriginScore(basetypes.OriginLSPDispatch), basetypes.OriginScore(e.Origin))
			assert.Equal(t, basetypes.OriginLSPDispatch, e.Origin)
		}
	}
	assert.True(t, found, "implements edge must exist")
}

// TestEnrichFromIndex_NewCallsEdge verifies that SCIP adds a new calls edge when no pre-existing edge exists.
func TestEnrichFromIndex_NewCallsEdge(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"), Kind: basetypes.KindFunction, Name: "Caller",
		FilePath: "main.go", StartLine: 5, EndLine: 15, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Target", "main.go"), Kind: basetypes.KindFunction, Name: "Target",
		FilePath: "main.go", StartLine: 17, EndLine: 25, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 6}, Symbol: "main.Caller()", SymbolRoles: scipclient.SymbolRole_Definition},   // line 5
			{Range: []int32{16, 0, 16, 6}, Symbol: "main.Target()", SymbolRoles: scipclient.SymbolRole_Definition}, // line 17
			{Range: []int32{7, 0, 7, 6}, Symbol: "main.Target()", SymbolRoles: scipclient.SymbolRole_Call},         // line 8 call
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 0, result.EdgesConfirmed, "no existing edge to confirm")
	require.Equal(t, 1, result.EdgesAdded, "new calls edge must be added")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"))
	require.Len(t, edges, 1)
	assert.Equal(t, scipTestNodeID(basetypes.KindFunction, "Target", "main.go"), edges[0].To)
	assert.Equal(t, basetypes.EdgeCalls, edges[0].Kind)
	assert.Equal(t, 1.0, basetypes.OriginScore(edges[0].Origin))
}

// TestClaimSCIPEdge_LineMismatch verifies that claimSCIPEdge does not confirm an edge when the line does not match.
func TestClaimSCIPEdge_LineMismatch(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fromID := scipTestNodeID(basetypes.KindFunction, "Caller", "main.go")
	toID := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Target", Language: "go", IsResolved: false}.ToNodeID()
	g.AddEdge(&basetypes.Edge{
		From: fromID, To: toID, Kind: basetypes.EdgeCalls,
		Line: 8, Origin: basetypes.OriginASTInferred,
	})
	result, err := claimSCIPEdge(context.Background(), g, fromID, toID, 7, "scip-go")
	require.NoError(t, err)
	assert.Nil(t, result, "should not claim edge with different line")
	edges := testgraph.OutEdges(context.Background(), g, fromID)
	require.Len(t, edges, 1)
	assert.Equal(t, basetypes.OriginASTInferred, edges[0].Origin, "origin should remain unchanged")
}

// TestClaimSCIPEdge_AmbiguousTopScore verifies that edges are not confirmed when top-score candidates are not unique.
func TestClaimSCIPEdge_AmbiguousTopScore(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	fromID := scipTestNodeID(basetypes.KindFunction, "Caller", "main.go")
	g.AddEdge(&basetypes.Edge{
		From: fromID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "pkg1", Language: "go", IsResolved: false}.ToNodeID(), Kind: basetypes.EdgeCalls,
		Line: 8, Origin: basetypes.OriginASTInferred,
	})
	g.AddEdge(&basetypes.Edge{
		From: fromID, To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "pkg2", Language: "go", IsResolved: false}.ToNodeID(), Kind: basetypes.EdgeCalls,
		Line: 8, Origin: basetypes.OriginASTInferred,
	})
	result, err := claimSCIPEdge(context.Background(), g, fromID, basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "pkg", Language: "go", IsResolved: true}.ToNodeID(), 8, "scip-go")
	require.NoError(t, err)
	assert.Nil(t, result, "ambiguous top-score candidates should not be claimed")
	edges := testgraph.OutEdges(context.Background(), g, fromID)
	require.Len(t, edges, 2)
	assert.Equal(t, basetypes.OriginASTInferred, edges[0].Origin)
	assert.Equal(t, basetypes.OriginASTInferred, edges[1].Origin)
}

// TestEnrichFromIndex_CallRoleEdge verifies that SCIP SymbolRoles_Call generates a calls edge.
func TestEnrichFromIndex_CallRoleEdge(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"), Kind: basetypes.KindFunction, Name: "Caller",
		FilePath: "main.go", StartLine: 5, EndLine: 15, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Target", "main.go"), Kind: basetypes.KindFunction, Name: "Target",
		FilePath: "main.go", StartLine: 17, EndLine: 25, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 6}, Symbol: "main.Caller()", SymbolRoles: 1},   // Definition
			{Range: []int32{16, 0, 16, 6}, Symbol: "main.Target()", SymbolRoles: 1}, // Definition
			{Range: []int32{7, 0, 7, 6}, Symbol: "main.Target()", SymbolRoles: 18},  // Call (0x12 = Reference + Call)
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 1, result.EdgesAdded, "calls edge must be added based on SymbolRoles_Call")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "Caller", "main.go"))
	require.Len(t, edges, 1)
	assert.Equal(t, basetypes.EdgeCalls, edges[0].Kind, "edge kind should be calls")
}

// TestEnrichFromIndex_TypeRoleEdge verifies that SCIP SymbolRoles_Type generates a references edge (type reference).
func TestEnrichFromIndex_TypeRoleEdge(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "Func", "main.go"), Kind: basetypes.KindFunction, Name: "Func",
		FilePath: "main.go", StartLine: 5, EndLine: 15, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindType, "MyType", "main.go"), Kind: basetypes.KindType, Name: "MyType",
		FilePath: "main.go", StartLine: 17, EndLine: 25, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 4}, Symbol: "main.Func()", SymbolRoles: 1},   // Definition
			{Range: []int32{16, 0, 16, 7}, Symbol: "main.MyType", SymbolRoles: 1}, // Definition
			{Range: []int32{7, 0, 7, 7}, Symbol: "main.MyType", SymbolRoles: 34},  // Type (0x22 = Reference + Type)
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 1, result.EdgesAdded, "references edge must be added based on SymbolRoles_Type")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "Func", "main.go"))
	require.Len(t, edges, 1)
	assert.Equal(t, basetypes.EdgeReferences, edges[0].Kind, "edge kind should be references")
}

func TestEnrichFromIndexConvertsDocumentRangeEncodingToPublicByteColumn(t *testing.T) {
	for _, test := range []struct {
		name             string
		positionEncoding scipclient.SCIPPositionEncoding
		diskEncoding     scipclient.SCIPTextEncoding
		includeText      bool
		wantSourceColumn int
		wantDiagnostic   string
	}{
		{name: "explicit UTF-16", positionEncoding: scipclient.SCIPPositionEncodingUTF16, diskEncoding: scipclient.SCIPTextEncodingUTF16, includeText: true, wantSourceColumn: 8},
		{name: "unspecified remains unknown despite UTF-16 disk metadata", positionEncoding: scipclient.SCIPPositionEncodingUnspecified, diskEncoding: scipclient.SCIPTextEncodingUTF16, includeText: true, wantSourceColumn: 0, wantDiagnostic: diagnosticSCIPRangeEncodingUnknown},
		{name: "missing source remains unknown", positionEncoding: scipclient.SCIPPositionEncodingUTF16, diskEncoding: scipclient.SCIPTextEncodingUTF8, wantSourceColumn: 0, wantDiagnostic: diagnosticSCIPSourceSnapshotUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			source := "\n你好 target\n你好 target\n"
			p := NewProvider("scip-go", nil, []string{"go"}, 1, nil)
			g := graph_memory.New()
			callerID := scipTestNodeID(basetypes.KindFunction, "Caller", "main.go")
			targetID := scipTestNodeID(basetypes.KindFunction, "Target", "main.go")
			g.AddNode(&basetypes.Node{ID: callerID, Kind: basetypes.KindFunction, Name: "Caller", FilePath: "main.go", StartLine: 3, EndLine: 3, Language: "go"})
			g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindFunction, Name: "Target", FilePath: "main.go", StartLine: 2, EndLine: 2, Language: "go"})
			index := &scipclient.SCIPIndex{
				Metadata: &scipclient.SCIPMetadata{TextDocumentEncoding: test.diskEncoding},
				Documents: []scipclient.SCIPDocument{{
					RelativePath:     "main.go",
					PositionEncoding: test.positionEncoding,
					Occurrences: []scipclient.SCIPOccurrence{
						{Range: []int32{1, 3, 1, 9}, Symbol: "main.Target()", SymbolRoles: scipclient.SymbolRole_Definition},
						{Range: []int32{2, 3, 2, 9}, Symbol: "main.Target()", SymbolRoles: scipclient.SymbolRole_Reference | scipclient.SymbolRole_Call},
					},
				}},
			}
			if test.includeText {
				index.Documents[0].Text = source
			}
			result, err := p.enrichFromIndex(t.Context(), g, index, root)
			require.NoError(t, err)
			require.Equal(t, 1, result.EdgesAdded)
			edges := testgraph.OutEdges(t.Context(), g, callerID)
			require.Len(t, edges, 1)
			require.Equal(t, test.wantSourceColumn, edges[0].SourceCol)
			if test.wantDiagnostic != "" {
				require.Equal(t, 1, result.DiagnosticCounts[test.wantDiagnostic])
				require.Len(t, result.Diagnostics, 1)
			} else {
				require.Empty(t, result.Diagnostics)
			}
		})
	}
}

func TestEnrichFromIndexRejectsMalformedRangeWithoutSourceSnapshot(t *testing.T) {
	p := NewProvider("scip-go", nil, []string{"go"}, 1, nil)
	g := graph_memory.New()
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath:     "missing.go",
		PositionEncoding: scipclient.SCIPPositionEncodingUTF16,
		Occurrences: []scipclient.SCIPOccurrence{{
			Range: []int32{0, -1, 0, 2}, Symbol: "main.Target", SymbolRoles: scipclient.SymbolRole_Definition,
		}},
	}}}

	result, err := p.enrichFromIndex(t.Context(), g, index, t.TempDir())
	require.Error(t, err)
	require.Nil(t, result)
}

func TestEnrichFromIndexRejectsOutOfRangeUnspecifiedRange(t *testing.T) {
	p := NewProvider("scip-go", nil, []string{"go"}, 1, nil)
	g := graph_memory.New()
	callerID := scipTestNodeID(basetypes.KindFunction, "Caller", "main.go")
	targetID := scipTestNodeID(basetypes.KindFunction, "Target", "main.go")
	g.AddNode(&basetypes.Node{ID: callerID, Kind: basetypes.KindFunction, Name: "Caller", FilePath: "main.go", StartLine: 1, EndLine: 1, Language: "go"})
	g.AddNode(&basetypes.Node{ID: targetID, Kind: basetypes.KindFunction, Name: "Target", FilePath: "main.go", StartLine: 1, EndLine: 1, Language: "go"})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Text:         "target",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{0, 0, 0, 6}, Symbol: "main.Target", SymbolRoles: scipclient.SymbolRole_Definition},
			{Range: []int32{0, 9, 0, 10}, Symbol: "main.Target", SymbolRoles: scipclient.SymbolRole_Reference | scipclient.SymbolRole_Call},
		},
	}}}

	result, err := p.enrichFromIndex(t.Context(), g, index, t.TempDir())
	require.ErrorIs(t, err, basetypes.ErrInvalidSourceCoordinate)
	require.Nil(t, result)
	require.Empty(t, testgraph.OutEdges(t.Context(), g, callerID))
}

// TestEnrichFromIndex_ImplementationRoleEdge verifies that SCIP SymbolRoles_Implementation generates an implements edge.
func TestEnrichFromIndex_ImplementationRoleEdge(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindType, "MyStruct", "main.go"), Kind: basetypes.KindType, Name: "MyStruct",
		FilePath: "main.go", StartLine: 5, EndLine: 15, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindInterface, "MyInterface", "main.go"), Kind: basetypes.KindInterface, Name: "MyInterface",
		FilePath: "main.go", StartLine: 17, EndLine: 25, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{4, 0, 4, 8}, Symbol: "main.MyStruct", SymbolRoles: 5},       // Definition + Implementation
			{Range: []int32{16, 0, 16, 12}, Symbol: "main.MyInterface", SymbolRoles: 1}, // Definition
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 1, result.EdgesAdded, "implements edge must be added based on SymbolRoles_Implementation")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindType, "MyStruct", "main.go"))
	require.Len(t, edges, 1)
	assert.Equal(t, basetypes.EdgeImplements, edges[0].Kind, "edge kind should be implements")
}

// TestEnrichFromIndex_InterfaceMethodDeclarationCall verifies that an interface method call with the Declaration role still produces a calls edge.
func TestEnrichFromIndex_InterfaceMethodDeclarationCall(t *testing.T) {
	t.Parallel()
	p := NewProvider("scip-go", nil, []string{"go"}, 120, nil)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindFunction, "GreetAndPrint", "main.go"), Kind: basetypes.KindFunction, Name: "GreetAndPrint",
		FilePath: "main.go", StartLine: 14, EndLine: 17, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: scipTestNodeID(basetypes.KindMethod, "Greet", "main.go"), Kind: basetypes.KindMethod, Name: "Greet",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	index := &scipclient.SCIPIndex{Documents: []scipclient.SCIPDocument{{
		RelativePath: "main.go",
		Occurrences: []scipclient.SCIPOccurrence{
			{Range: []int32{14, 0, 14, 13}, Symbol: "main.GreetAndPrint()", SymbolRoles: 1},
			{Range: []int32{5, 1, 5, 6}, Symbol: "main.Greeter.Greet()", SymbolRoles: 1},
			{Range: []int32{15, 9, 15, 14}, Symbol: "main.Greeter.Greet()", SymbolRoles: scipclient.SymbolRole_Reference | scipclient.SymbolRole_Declaration},
		},
	}}}
	result, _ := p.enrichFromIndex(context.Background(), g, index, "/tmp/repo")
	require.Equal(t, 2, result.SymbolsCovered)
	require.Equal(t, 1, result.EdgesAdded, "interface method declaration occurrence should still produce calls edge")
	edges := testgraph.OutEdges(context.Background(), g, scipTestNodeID(basetypes.KindFunction, "GreetAndPrint", "main.go"))
	require.Len(t, edges, 1)
	assert.Equal(t, scipTestNodeID(basetypes.KindMethod, "Greet", "main.go"), edges[0].To)
	assert.Equal(t, basetypes.EdgeCalls, edges[0].Kind)
}

// TestInferEdgeKindFromRoles verifies that inferEdgeKindFromRoles returns the correct edge type based on SymbolRoles.
func TestInferEdgeKindFromRoles(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name        string
		symbolRoles int32
		toKind      basetypes.NodeKind
		expected    basetypes.EdgeKind
	}{
		{"Call role", 18, basetypes.KindFunction, basetypes.EdgeCalls},
		{"Type role", 34, basetypes.KindType, basetypes.EdgeReferences},
		{"Implementation role", 5, basetypes.KindType, basetypes.EdgeImplements},
		{"Parameter role", 66, basetypes.KindFunction, basetypes.EdgeParamOf},
		{"Receiver role", 130, basetypes.KindType, basetypes.EdgeMemberOf},
		{"Reference role", 2, basetypes.KindFunction, basetypes.EdgeReferences},
		{"Reference value role", 2, basetypes.KindVariable, basetypes.EdgeReads},
		{"Declaration interface method", 10, basetypes.KindMethod, basetypes.EdgeCalls},
		{"Fallback to node type", 0, basetypes.KindFunction, basetypes.EdgeCalls},
		{"Fallback to node type for type", 0, basetypes.KindType, basetypes.EdgeReferences},
		{"Nil target", 2, "", ""},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var to *basetypes.Node
			if tc.toKind != "" {
				to = &basetypes.Node{Kind: tc.toKind}
			}
			result := inferEdgeKindFromRoles(&basetypes.Node{}, to, tc.symbolRoles)
			assert.Equal(t, tc.expected, result)
		})
	}
}

func scipTestNodeID(kind basetypes.NodeKind, name, filePath string) string {
	return basetypes.ToNode{NodeKind: kind, Name: name, FilePath: filePath, IsResolved: true}.ToNodeID()
}
