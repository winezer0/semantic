package goanalysis

import (
	"context"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
)

// TestObjectImportPath verifies package and supported universe-object attribution.
func TestObjectImportPath(t *testing.T) {
	t.Parallel()
	pkg := types.NewPackage("example.com/p", "p")
	errorType := types.Universe.Lookup("error").Type()
	errorMethod := types.NewMethodSet(errorType).At(0).Obj()
	cases := []struct {
		name string
		obj  types.Object
		want string
	}{
		{name: "nil", want: ""},
		{name: "package object", obj: types.NewVar(0, pkg, "Value", types.Typ[types.Int]), want: "example.com/p"},
		{name: "plain builtin", obj: types.Universe.Lookup("len"), want: ""},
		{name: "builtin interface method", obj: errorMethod, want: "builtin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, objectImportPath(tc.obj))
		})
	}
}

// External symbol ID generator — uses ToNode.EncodeToNode() uniformly, avoiding hardcoded format strings
var (
	fmtPrintlnID = basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: basetypes.KindFunction, Name: "Println", PkgName: "fmt",
		Language: "go", IsResolved: true,
	}).NativeNodeID()

	fmtStringerID = basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: basetypes.KindInterface, Name: "Stringer", PkgName: "fmt",
		Language: "go", IsResolved: true,
	}).NativeNodeID()

	osFileWriteID = basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: basetypes.KindMethod, Name: "Write", TypeName: "File", PkgName: "os",
		Language: "go", IsResolved: true,
	}).NativeNodeID()
)

// externalNodeIDByToNode generates a uniform external symbol ID from symbol information
func externalNodeIDByToNode(kind basetypes.NodeKind, name, pkg, typeName string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: kind, Name: name, PkgName: pkg, TypeName: typeName,
		Language: "go", IsResolved: true,
	}).NativeNodeID()
}

// isExternalFixtureNode checks the persisted declaration facts.
func isExternalFixtureNode(node *basetypes.Node) bool {
	return node.PkgName != "" && node.FilePath == ""
}

// stdlibCallerFixture writes a single-package module that calls fmt.Println (stdlib top-level function) and uses
// fmt.Stringer (stdlib interface). Used to drive externals attribution tests.
func stdlibCallerFixture(t *testing.T, root string) {
	t.Helper()
	writeGoMod(t, root, "example.com/stdlib")
	writeFile(t, root, "main.go", `package main

import "fmt"

type Banner struct{}

func (b Banner) String() string { return "hi" }

func Greet() {
	fmt.Println("hello")
	var _ fmt.Stringer = Banner{}
}
`)
}

func TestExternals_AttributesStdlibCallToModuleNode(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "Banner", "main.go"), Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "String", "main.go"), Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	// fmt.Println materialises as a uniform-format external function node
	println := testgraph.Node(context.Background(), g, fmtPrintlnID)
	require.NotNil(t, println, "expected synthetic node for fmt.Println")
	assert.Equal(t, basetypes.KindFunction, println.Kind)
	assert.Equal(t, "Println", println.Name)
	assert.Equal(t, "go", println.Language)
	require.NotNil(t, println.Meta)
	assert.Equal(t, basetypes.ModuleStandardLibrary, println.ModuleClass)
	assert.Equal(t, basetypes.ResolutionExternal, println.ResolutionState)
	assert.Equal(t, "stdlib", println.Meta[basetypes.MetaModuleKind])
	assert.Equal(t, "fmt", println.Meta[basetypes.MetaImportPath])
	assert.Equal(t, "go-typecheck", println.Meta[basetypes.MetaSemanticSource])
	sig, _ := println.Meta[basetypes.MetaSignature].(string)
	assert.Contains(t, sig, "Println")

	// Standard library module node materialises only once.
	stdlib := testgraph.Node(context.Background(), g, stdlibModuleID)
	require.NotNil(t, stdlib, "expected synthetic stdlib module node")
	assert.Equal(t, basetypes.KindModule, stdlib.Kind)
	assert.Equal(t, "stdlib", stdlib.Meta[basetypes.MetaModuleKind])

	// Greet → fmt.Println connects via EdgeCalls with lsp_resolved provenance.
	var callEdge *basetypes.Edge
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Greet", "main.go")) {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			callEdge = e
			break
		}
	}

	require.NotNil(t, callEdge, "expected EdgeCalls Greet → fmt.Println")
	assert.Equal(t, basetypes.OriginLSPResolved, callEdge.Origin)
	assert.Equal(t, "go-typecheck", callEdge.Meta[basetypes.MetaSemanticSource])

	// External symbol → module connects via EdgeDependsOnModule.
	var modEdge *basetypes.Edge
	for _, e := range testgraph.OutEdges(context.Background(), g, fmtPrintlnID) {
		if e.To == stdlibModuleID && e.Kind == basetypes.EdgeDependsOnModule {
			modEdge = e
			break
		}
	}
	require.NotNil(t, modEdge, "external symbol must link to its module via EdgeDependsOnModule")
	assert.Equal(t, basetypes.OriginLSPResolved, modEdge.Origin)

	// fmt.Stringer materialises as a KindInterface external node.
	stringer := testgraph.Node(context.Background(), g, fmtStringerID)
	require.NotNil(t, stringer, "expected synthetic node for fmt.Stringer")
	assert.Equal(t, basetypes.KindInterface, stringer.Kind)
}

func TestExternals_DepInModuleCacheGetsModuleNode(t *testing.T) {
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	t.Setenv("GOFLAGS", "-mod=mod")

	writeFile(t, root, "go.mod", `module example.com/depcaller

go 1.21

require golang.org/x/tools v0.20.0
`)
	writeFile(t, root, "main.go", `package main

import "golang.org/x/tools/go/packages"

func Use() *packages.Config {
	return &packages.Config{}
}
`)
	runGo(t, root, "mod", "download")

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Use", "main.go"), Kind: basetypes.KindFunction, Name: "Use",
		FilePath: "main.go", StartLine: 5, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	res, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	require.NotNil(t, res)

	expectedModuleID := basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName("golang.org/x/tools"),
		PkgName:    "golang.org/x/tools",
		Language:   "go",
		Version:    "v0.20.0",
		IsResolved: true,
	}).NativeNodeID()
	var foundModule *basetypes.Node
	for _, n := range testgraph.AllNodes(context.Background(), g) {
		if n.Kind != basetypes.KindModule {
			continue
		}
		if n.ID == expectedModuleID {
			foundModule = n
			break
		}
	}
	require.NotNil(t, foundModule, "expected x/tools module node with module metadata")
	assert.Equal(t, "module_cache", foundModule.Meta[basetypes.MetaModuleKind])
	assert.Equal(t, "go", foundModule.Language)

	var edge *basetypes.Edge
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Use", "main.go")) {
		node := testgraph.Node(t.Context(), g, e.To)
		if node != nil && node.PkgName == "golang.org/x/tools/go/packages" {
			edge = e
			break
		}
	}
	require.NotNil(t, edge, "expected an edge from Use to a packages.* external node")
	assert.Equal(t, basetypes.OriginLSPResolved, edge.Origin)
}

func TestExternals_ClaimsResolverStubEdge(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "Banner", "main.go"), Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "String", "main.go"), Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	stubEdge := &basetypes.Edge{
		From: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: "go", Name: "Println", PkgName: "fmt", IsResolved: true}.InitToNodeID(), Kind: basetypes.EdgeCalls,
		TargetModuleClass: basetypes.ModuleStandardLibrary,
		ResolutionState:   basetypes.ResolutionExternal,
		SourceFile:        "main.go", Line: 10,
		Origin: basetypes.OriginTextMatched,
	}
	g.AddEdge(stubEdge)

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	// The original stub edge still points to the same node after enrichment upgrades,
	// verify that Origin/Confidence have been upgraded.

	var realEdge *basetypes.Edge
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Greet", "main.go")) {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			realEdge = e
			break
		}
	}
	require.NotNil(t, realEdge)
	assert.Equal(t, basetypes.OriginLSPResolved, realEdge.Origin, "claimed stub edges must be promoted to lsp_resolved")
	assert.Equal(t, 1.0, basetypes.OriginScore(realEdge.Origin))
	require.NotNil(t, realEdge.Meta)
	assert.Equal(t, "go-typecheck", realEdge.Meta[basetypes.MetaSemanticSource])

	// The same stub edge pointer must point to the real node.
	assert.Same(t, stubEdge, realEdge, "canonical stub edge should still be upgraded in place")
}

func TestExternals_ClaimsCanonicalStubByImportPathAndLine(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	// The parser emits canonical unresolved receiver targets for external calls (e.g. os.Stdout.Write).
	// Semantic attribution may claim the edge only when import path and line agree.
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/methodcall")
	writeFile(t, root, "main.go", `package main

import "os"

func Write() {
	os.Stdout.Write([]byte("x"))
}
`)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Write", "main.go"), Kind: basetypes.KindFunction, Name: "Write",
		FilePath: "main.go", StartLine: 5, EndLine: 7, Language: "go",
	})
	stubEdge := &basetypes.Edge{
		From: goTestNodeID(basetypes.KindFunction, "Write", "main.go"), To: basetypes.ToNode{NodeKind: basetypes.KindMethod, Language: basetypes.LanguageGo, Name: "Write", Method: "Write", PkgName: "os", TypeName: "File", IsResolved: false}.InitToNodeID(), Kind: basetypes.EdgeCalls,
		SourceFile: "main.go", Line: 6,
		Origin: basetypes.OriginTextMatched,
	}
	g.AddEdge(stubEdge)

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	// The real external method node should hold the call.
	realNode := testgraph.Node(context.Background(), g, osFileWriteID)
	require.NotNil(t, realNode, "expected os.File.Write external node to be created")
	assert.Equal(t, basetypes.KindMethod, realNode.Kind)
	assert.Equal(t, "File", realNode.Meta[basetypes.MetaReceiver])

	var realEdge *basetypes.Edge
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Write", "main.go")) {
		if e.To == osFileWriteID && e.Kind == basetypes.EdgeCalls {
			realEdge = e
			break
		}
	}
	require.NotNil(t, realEdge, "expected EdgeCalls Write → os.File.Write")
	assert.Equal(t, basetypes.OriginLSPResolved, realEdge.Origin)
	assert.Same(t, stubEdge, realEdge, "canonical unresolved edge should be upgraded in place")
}

func TestExternals_ClaimsLocalReceiverMethodStub(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	// A selector whose receiver is a local parameter has no package path in the
	// parser stub. The receiver type and source location still identify the
	// external method resolved by go/types.
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/localreceiver")
	writeFile(t, root, "main.go", `package main

import "io"

func ReadOne(r io.Reader, buf []byte) {
	_, _ = r.Read(buf)
}
`)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "ReadOne", "main.go"), Kind: basetypes.KindFunction, Name: "ReadOne",
		FilePath: "main.go", StartLine: 5, EndLine: 7, Language: basetypes.LanguageGo,
	})
	stubEdge := &basetypes.Edge{
		From: goTestNodeID(basetypes.KindFunction, "ReadOne", "main.go"),
		To: basetypes.ToNode{
			NodeKind: basetypes.KindMethod, Method: "Read", Name: "Read",
			FilePath: "main.go", StartLine: 6, Language: basetypes.LanguageGo,
			IsResolved: false,
		}.InitToNodeID(),
		Kind: basetypes.EdgeCalls, SourceFile: "main.go", Line: 6,
		Origin: basetypes.OriginTextMatched,
	}
	g.AddEdge(stubEdge)

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	expectedID := basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: basetypes.KindMethod, Name: "Read", TypeName: "Reader", PkgName: "io",
		Language: basetypes.LanguageGo, IsResolved: true,
	}).NativeNodeID()
	realNode := testgraph.Node(context.Background(), g, expectedID)
	require.NotNil(t, realNode, "expected io.Reader.Read external method node")

	var realEdge *basetypes.Edge
	for _, edge := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "ReadOne", "main.go")) {
		if edge.To == expectedID && edge.Kind == basetypes.EdgeCalls {
			realEdge = edge
			break
		}
	}
	require.NotNil(t, realEdge, "expected EdgeCalls ReadOne to io.Reader.Read")
	assert.Equal(t, basetypes.OriginLSPResolved, realEdge.Origin)
	assert.Same(t, stubEdge, realEdge, "local receiver stub should be upgraded in place")
}

func TestExternals_CanonicalClaimDoesNotMatchAcrossLines(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	// Conservative check: if the stub edge is on a different line, canonical claiming must not match —
	// otherwise it would corrupt same-named but unrelated out-edges.
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "Banner", "main.go"), Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "String", "main.go"), Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})
	wrongLineStub := &basetypes.Edge{
		From: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: basetypes.LanguageGo, Name: "Println", PkgName: "fmt", IsResolved: false}.InitToNodeID(), Kind: basetypes.EdgeCalls,
		SourceFile: "main.go", Line: 99,
	}
	g.AddEdge(wrongLineStub)

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	stillThere := false
	for _, e := range testgraph.InEdges(context.Background(), g, wrongLineStub.To) {
		_ = e
		stillThere = true
	}
	assert.True(t, stillThere, "canonical unresolved target must remain unclaimed across lines")
}

func TestIsCanonicalUnresolvedTarget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target string
		want   bool
	}{
		{
			name: "canonical unresolved target is accepted",
			target: basetypes.ToNode{
				NodeKind:   basetypes.KindMethod,
				Language:   basetypes.LanguageGo,
				Name:       "Write",
				PkgName:    "os",
				TypeName:   "File",
				IsResolved: false,
			}.InitToNodeID(),
			want: true,
		},
		{
			name:   "legacy unresolved suffix format is rejected",
			target: "UNRS::*.Write",
			want:   false,
		},
		{
			name:   "bare trailing name is rejected",
			target: "*.Write",
			want:   false,
		},
		{
			name:   "resolved target is rejected",
			target: basetypes.ToNode{NodeKind: basetypes.KindMethod, Language: basetypes.LanguageGo, Name: "Write", PkgName: "os", TypeName: "File", IsResolved: true}.InitToNodeID(),
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isCanonicalUnresolvedTarget(tt.target))
		})
	}
}

func TestIsStubTarget_CanonicalUnresolvedOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		target      string
		moduleClass basetypes.ModuleClass
		want        bool
	}{
		{
			name: "canonical unresolved target is accepted",
			target: basetypes.ToNode{
				NodeKind:   basetypes.KindMethod,
				Language:   basetypes.LanguageGo,
				Name:       "Write",
				PkgName:    "os",
				TypeName:   "File",
				IsResolved: false,
			}.InitToNodeID(),
			want: true,
		},
		{
			name:   "legacy unresolved suffix format is rejected as stub target",
			target: "UNRS::*.Write",
			want:   false,
		},
		{
			name:   "bare trailing name is rejected as stub target",
			target: "*.Write",
			want:   false,
		},
		{
			name:        "external classification is a stub boundary",
			target:      "UNRS::*.Write",
			moduleClass: basetypes.ModuleDependency,
			want:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edge := &basetypes.Edge{To: tt.target, TargetModuleClass: tt.moduleClass}
			got := basetypes.IsExternalEdge(edge) || isCanonicalUnresolvedTarget(edge.To)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestStubTargetTrailingNameMatches_CanonicalOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		target string
		want   bool
	}{
		{
			name: "canonical unresolved target matches exact name",
			target: basetypes.ToNode{
				NodeKind:   basetypes.KindMethod,
				Language:   basetypes.LanguageGo,
				Name:       "Write",
				PkgName:    "os",
				TypeName:   "File",
				IsResolved: false,
			}.InitToNodeID(),
			want: true,
		},
		{
			name:   "legacy unresolved suffix format is rejected",
			target: "UNRS::*.Write",
			want:   false,
		},
		{
			name:   "bare trailing name is rejected",
			target: "*.Write",
			want:   false,
		},
		{
			name:   "canonical target with different name does not match",
			target: basetypes.ToNode{NodeKind: basetypes.KindMethod, Language: basetypes.LanguageGo, Name: "Read", PkgName: "os", TypeName: "File", IsResolved: false}.InitToNodeID(),
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, stubTargetTrailingNameMatches(tt.target, "Write"))
		})
	}
}

func TestExternals_SkipsBuiltinsAndUniverseScope(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/builtins")
	writeFile(t, root, "main.go", `package main

func Loop(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return len(xs) + n
}
`)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Loop", "main.go"), Kind: basetypes.KindFunction, Name: "Loop",
		FilePath: "main.go", StartLine: 3, EndLine: 9, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	for _, n := range testgraph.AllNodes(context.Background(), g) {
		if n.Kind == basetypes.KindModule {
			continue
		}
		if !isExternalFixtureNode(n) {
			continue
		}
		t.Fatalf("unexpected external node from universe-scope obj: %s", n.ID)
	}
}

func TestExternals_IdempotentOnReEnrich(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Greet", "main.go"), Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "Banner", "main.go"), Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "String", "main.go"), Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	_, err = p.Enrich(context.Background(), g, root)
	require.NoError(t, err)

	// Count Greet → fmt.Println edges. Re-enrichment must not produce duplicates.
	matchingEdges := 0
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Greet", "main.go")) {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			matchingEdges++
		}
	}
	assert.Equal(t, 1, matchingEdges, "re-enrichment must not duplicate the external call edge")

	// Standard library module node count should be exactly one.
	count := 0
	for _, n := range testgraph.AllNodes(context.Background(), g) {
		if n.ID == stdlibModuleID {
			count++
		}
	}
	assert.Equal(t, 1, count)
}
