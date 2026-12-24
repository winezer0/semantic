package tstypes

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
	"github.com/winezer0/semantic/tstypes/lang/python"
)

// TestRepeatedCallsPreserveColumns verifies real extraction, retargeting, and repeated enrichment.
func TestRepeatedCallsPreserveColumns(t *testing.T) {
	g, root := buildFixture(t, map[string]string{"app.py": "class Svc:\n    def run(self): pass\ndef handle(s: Svc):\n    s.run(); s.run()\n    s.run()\n"})
	caller := nodeByNameKind(t, g, "handle", basetypes.KindFunction)
	target := nodeByNameKind(t, g, "run", basetypes.KindMethod)
	provider := NewProvider(python.PythonSpec(), nil)
	for pass := 0; pass < 2; pass++ {
		if _, err := provider.Enrich(context.Background(), g, root); err != nil {
			t.Fatal(err)
		}
		var positions []basetypes.LexicalPosition
		for _, edge := range testgraph.OutEdges(context.Background(), g, caller.ID) {
			if edge.Kind != basetypes.EdgeCalls || edge.To != target.ID {
				continue
			}
			positions = append(positions, basetypes.LexicalPosition{Line: edge.Line, Column: edge.SourceCol})
			span, ok := basetypes.CallSourceSpanFromMeta(edge.Meta)
			if !ok || span.StartCol != edge.SourceCol || span.StartLine != edge.Line {
				t.Fatalf("missing occurrence span: %+v", edge)
			}
		}
		sort.Slice(positions, func(i, j int) bool {
			return positions[i].Line < positions[j].Line || positions[i].Line == positions[j].Line && positions[i].Column < positions[j].Column
		})
		want := []basetypes.LexicalPosition{{Line: 4, Column: 5}, {Line: 4, Column: 14}, {Line: 5, Column: 5}}
		if !reflect.DeepEqual(want, positions) {
			t.Fatalf("pass %d: positions = %v, want %v", pass, positions, want)
		}
	}
}

// TestCallRefinementPreservesOtherOccurrences checks creation, confirmation, unknown and stronger evidence.
func TestCallRefinementPreservesOtherOccurrences(t *testing.T) {
	span := basetypes.SyntaxFact{Type: "call", StartByte: 10, EndByte: 15, StartLine: 2, EndLine: 2, StartCol: 3, EndCol: 8}
	call := callFact{line: 2, column: 3, span: span, method: "run"}
	spanMeta, ok := basetypes.CallSourceSpanMetadata(span)
	if !ok {
		t.Fatal("invalid test span")
	}
	caller := &basetypes.Node{ID: "caller"}
	target := &basetypes.Node{ID: basetypes.ToNode{Name: "run", NodeKind: basetypes.KindMethod, IsResolved: true}.ToNodeID()}
	for _, mode := range []string{"new", "confirm", "retarget", "other_line", "unknown_column", "stronger", "other_method"} {
		t.Run(mode, func(t *testing.T) {
			g := memstore.New()
			a := newApplier(t.Context(), g, python.PythonSpec(), "python-types")
			old := &basetypes.Edge{From: caller.ID, To: target.ID, Kind: basetypes.EdgeCalls, SourceFile: "app.py", Line: 2, SourceCol: 3, Origin: basetypes.OriginASTInferred,
				Meta: map[string]any{basetypes.MetaCallSourceSpan: spanMeta}}
			switch mode {
			case "retarget", "stronger":
				old.To = basetypes.ToNode{Name: "run", NodeKind: basetypes.KindMethod, IsResolved: false}.ToNodeID()
			case "other_line":
				old.Line = 3
			case "unknown_column":
				old.SourceCol = 0
			case "other_method":
				old.To = basetypes.ToNode{Name: "stop", NodeKind: basetypes.KindMethod, IsResolved: false}.ToNodeID()
			}
			if mode == "stronger" {
				old.Origin = basetypes.OriginLSPResolved
				old.To = basetypes.ToNode{Name: "run", NodeKind: basetypes.KindMethod, QualName: "Other.run", IsResolved: true}.ToNodeID()
			}
			if mode != "new" {
				g.AddEdge(old)
			}
			result := &semtypes.EnrichResult{}
			if err := a.upgradeOrCreateCall(caller, target, call, "app.py", result); err != nil {
				t.Fatal(err)
			}
			var exact *basetypes.Edge
			outs := testgraph.OutEdges(t.Context(), g, caller.ID)
			for _, edge := range outs {
				if edge.To == target.ID && edge.Line == 2 && edge.SourceCol == 3 {
					exact = edge
				}
			}
			if exact == nil {
				t.Fatalf("missing exact occurrence: %+v", outs)
			}
			if source, exists := basetypes.CallSourceSpanFromMeta(exact.Meta); !exists || source != span {
				t.Fatalf("source span = %+v/%v", source, exists)
			}
			want := 1
			if mode == "other_line" || mode == "unknown_column" || mode == "stronger" || mode == "other_method" {
				want = 2
			}
			if len(outs) != want {
				t.Fatalf("edges = %+v, want %d", outs, want)
			}
			if err := a.upgradeOrCreateCall(caller, target, call, "app.py", result); err != nil {
				t.Fatal(err)
			}
			if got := len(testgraph.OutEdges(t.Context(), g, caller.ID)); got != want {
				t.Fatalf("repeated refinement added edges: %d", got)
			}
		})
	}
}

// TestCallOccurrenceRequiresExactEvidence checks missing positions and nested calls sharing a start.
func TestCallOccurrenceRequiresExactEvidence(t *testing.T) {
	span := basetypes.SyntaxFact{Type: "call", StartByte: 10, EndByte: 15, StartLine: 2, EndLine: 2, StartCol: 3, EndCol: 8}
	meta, ok := basetypes.CallSourceSpanMetadata(span)
	if !ok {
		t.Fatal("invalid test span")
	}
	for _, test := range []struct {
		name   string
		column int
		file   string
		meta   map[string]any
		want   bool
	}{
		{"exact", 3, "app.py", map[string]any{basetypes.MetaCallSourceSpan: meta}, true},
		{"unknown column", 0, "app.py", nil, false},
		{"other column", 12, "app.py", nil, false},
		{"other file", 3, "other.py", nil, false},
		{"unknown span", 3, "app.py", nil, false},
		{"nested call", 3, "app.py", map[string]any{basetypes.MetaCallSourceSpan: basetypes.SyntaxFact{Type: "call", StartByte: 10, EndByte: 20, StartLine: 2, EndLine: 2, StartCol: 3, EndCol: 13}}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			edge := &basetypes.Edge{Kind: basetypes.EdgeCalls, SourceFile: test.file, Line: 2, SourceCol: test.column, Meta: test.meta}
			if got := sameCallOccurrence(edge, callFact{line: 2, column: 3, span: span}, "app.py"); got != test.want {
				t.Fatalf("match = %v, want %v", got, test.want)
			}
		})
	}
}

// TestCallableOwnerUsesColumns verifies same-line siblings, closures, unknown spans, and half-open ends.
func TestCallableOwnerUsesColumns(t *testing.T) {
	outer := &basetypes.Node{ID: "outer", StartLine: 1, EndLine: 1, StartCol: 1, EndCol: 80}
	closure := &basetypes.Node{ID: "closure", StartLine: 1, EndLine: 1, StartCol: 20, EndCol: 40}
	sibling := &basetypes.Node{ID: "sibling", StartLine: 1, EndLine: 1, StartCol: 81, EndCol: 100}
	unknown := &basetypes.Node{ID: "unknown", StartLine: 1, EndLine: 1}
	idx := &fileIndex{funcs: []*basetypes.Node{unknown, sibling, outer, closure}}
	for _, test := range []struct {
		col  int
		want *basetypes.Node
	}{{0, nil}, {19, outer}, {20, closure}, {39, closure}, {40, outer}, {80, nil}, {81, sibling}, {100, nil}} {
		if got := idx.enclosingCallable(basetypes.LexicalPosition{Line: 1, Column: test.col}); got != test.want {
			t.Fatalf("column %d: owner = %v, want %v", test.col, got, test.want)
		}
	}
	duplicate := *closure
	duplicate.ID = "ambiguous"
	idx.funcs = append(idx.funcs, &duplicate)
	if got := idx.enclosingCallable(basetypes.LexicalPosition{Line: 1, Column: 30}); got != nil {
		t.Fatalf("ambiguous owner = %v", got)
	}
	if got := idx.declaredCallable(1); got != nil {
		t.Fatalf("ambiguous declaration = %v", got)
	}
	if got := idx.declaredCallable(2); got != nil {
		t.Fatalf("missing declaration = %v", got)
	}
}

// TestCallRefinementPropagatesCancellation prevents failed reads from becoming new call evidence.
func TestCallRefinementPropagatesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	a := newApplier(ctx, memstore.New(), python.PythonSpec(), "python-types")
	err := a.upgradeOrCreateCall(&basetypes.Node{ID: "caller"}, &basetypes.Node{ID: "target"}, callFact{}, "app.py", &semtypes.EnrichResult{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("read error = %v, want cancellation", err)
	}
}
