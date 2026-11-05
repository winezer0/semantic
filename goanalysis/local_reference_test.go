package goanalysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
)

// TestLocalReferenceClassification keeps lexical references separate from memory accesses.
func TestLocalReferenceClassification(t *testing.T) {
	const source = `package sample
var global string
type Box struct { Field string }
func use(param string, box Box) string {
 local := param
 const fixed = "x"
 return local + fixed + global + box.Field
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	if _, err := new(types.Config).Check("sample", fset, []*ast.File{file}, info); err != nil {
		t.Fatal(err)
	}
	want := map[string]basetypes.EdgeKind{
		"param": basetypes.EdgeReferences, "box": basetypes.EdgeReferences,
		"local": basetypes.EdgeReferences, "fixed": basetypes.EdgeReferences,
		"global": basetypes.EdgeReads, "Field": basetypes.EdgeReads,
	}
	seen := map[string]bool{}
	for ident, object := range info.Uses {
		expected, ok := want[ident.Name]
		if !ok {
			continue
		}
		seen[ident.Name] = true
		if got := primaryEdgeKindForObject(object); got != expected {
			t.Errorf("%s relation = %s, want %s", ident.Name, got, expected)
		}
		assertLocalReferenceMutation(t, object, expected)
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("missing checked use: %s", name)
		}
	}
}

// assertLocalReferenceMutation checks exact occurrence replacement while retaining sibling reads.
func assertLocalReferenceMutation(t *testing.T, object types.Object, expected basetypes.EdgeKind) {
	t.Helper()
	store := memstore.New()
	edge := &basetypes.Edge{From: "owner", To: object.Name(), Kind: basetypes.EdgeReads, SourceFile: "sample.go", Line: 7, SourceCol: 3,
		Origin: basetypes.OriginLSPResolved, Meta: map[string]any{basetypes.MetaSemanticSource: "go-typecheck"}}
	store.AddEdge(edge)
	sibling := *edge
	sibling.SourceCol = 9
	store.AddEdge(&sibling)
	if err := normalizeLocalReference(t.Context(), store, edge, object); err != nil {
		t.Fatal(err)
	}
	edges := testgraph.OutEdges(t.Context(), store, "owner")
	if len(edges) != 2 {
		t.Fatalf("reclassification lost occurrence identity: %+v", edges)
	}
	for _, actual := range edges {
		want := basetypes.EdgeReads
		if actual.SourceCol == 3 {
			want = expected
		}
		if actual.Kind != want || actual.Line != 7 || actual.SourceFile != "sample.go" || actual.Origin != basetypes.OriginLSPResolved || actual.Meta[basetypes.MetaSemanticSource] != "go-typecheck" {
			t.Fatalf("reclassification changed source evidence: %+v", actual)
		}
	}
}
