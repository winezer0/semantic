package goanalysis

import (
	"context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// resolvedTempDir wraps t.TempDir() with EvalSymlinks because on macOS
// t.TempDir() returns /var/folders/... while go/packages reports paths
// as /private/var/folders/... — the relativePath() prefix check would
// otherwise drop every file.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// TestHasModuleContextRequiresGoModule verifies that a workspace file alone does not establish a module context.
func TestHasModuleContextRequiresGoModule(t *testing.T) {
	t.Parallel()
	workspaceRoot := filepath.Join(t.TempDir(), "workspace")
	packageDir := filepath.Join(workspaceRoot, "pkg")
	require.NoError(t, os.MkdirAll(packageDir, 0o755))
	writeFile(t, workspaceRoot, "go.work", "go 1.21\n")
	assert.False(t, hasModuleContext(packageDir))
	writeFile(t, workspaceRoot, "go.mod", "module example.com/workspace\n\ngo 1.21\n")
	assert.True(t, hasModuleContext(packageDir))
}

// skipGoAnalysisIntegration skips tests that invoke Go package loading in short mode.
func skipGoAnalysisIntegration(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping Go package loading integration test in short mode")
	}
}
func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
}
func writeGoMod(t *testing.T, dir, module string) {
	t.Helper()
	writeFile(t, dir, "go.mod", "module "+module+"\n\ngo 1.21\n")
}
func runGo(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "go %v failed:\n%s", args, string(out))
}

// twoPackageCallerFixture writes a 2-package module where pkg/b/b.go calls
// pkg/a/a.go's Hello function. Used by the call-edge tests.
func twoPackageCallerFixture(t *testing.T, root string) {
	t.Helper()
	writeGoMod(t, root, "example.com/test")
	writeFile(t, root, "pkg/a/a.go", `package a

func Hello() string {
	return "hi"
}
`)
	writeFile(t, root, "pkg/b/b.go", `package b

import "example.com/test/pkg/a"

func Caller() string {
	return a.Hello()
}
`)
}
func newTestProvider(t *testing.T) *Provider {
	t.Helper()
	return NewProvider(false, nil)
}
func TestGoAnalysis_Available(t *testing.T) {
	t.Parallel()
	p := newTestProvider(t)
	assert.True(t, p.Available(), "go toolchain should be on PATH in tests")
	assert.Equal(t, "go-typecheck", p.Name())
	assert.Equal(t, []string{"go"}, p.Languages())
}

// TestNewProviderFromConfig_Enabled verifies that the factory creates the fixed typecheck provider.
func TestNewProviderFromConfig_Enabled(t *testing.T) {
	t.Parallel()
	base := semtypes.ProviderConfigEntry{Name: "go-typecheck", Enabled: true}
	tests := []struct {
		name         string
		enabled      bool
		includeTests bool
		want         bool
	}{
		{name: "enabled", enabled: true, includeTests: true, want: true},
		{name: "disabled", enabled: false, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := base
			entry.Enabled = tt.enabled
			cfg := &semtypes.GoAnalysisProviderConfig{
				ProviderConfigEntry: entry,
				Languages:           []string{"go"},
				IncludeTests:        tt.includeTests,
			}
			got := NewProviderFromConfig(cfg, nil)
			if tt.want {
				require.NotNil(t, got)
				assert.Equal(t, tt.includeTests, got.includeTest)
				return
			}
			require.Nil(t, got)
		})
	}
}
func TestGoAnalysis_RelativePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		absPath string
		root    string
		want    string
	}{
		{"inside root", "/repo/pkg/a/a.go", "/repo", "pkg/a/a.go"},
		{"at root", "/repo/main.go", "/repo", "main.go"},
		{"outside root returns empty", "/elsewhere/foo.go", "/repo", ""},
		{"empty repo", "/repo/main.go", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := relativePath(tt.absPath, tt.root)
			assert.Equal(t, tt.want, got)
		})
	}
}
func TestGoAnalysis_FindContainingFunc_PicksSmallest(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	// Outer function spans lines 10-30.
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Outer", "main.go"), Kind: basetypes.KindFunction, Name: "Outer",
		FilePath: "main.go", StartLine: 10, EndLine: 30, Language: "go",
	})
	// Inner method spans lines 15-20 (smaller, should win for line 17).
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "Inner", "main.go"), Kind: basetypes.KindMethod, Name: "Inner",
		FilePath: "main.go", StartLine: 15, EndLine: 20, Language: "go",
	})
	// Closure is the innermost callable and must own references in its body.
	closureID := goTestNodeID(basetypes.KindClosure, "Closure", "main.go")
	g.AddNode(&basetypes.Node{
		ID: closureID, Kind: basetypes.KindClosure, Name: "Closure",
		FilePath: "main.go", StartLine: 16, EndLine: 18, Language: "go",
	})
	paramID := goTestNodeID(basetypes.KindParam, "callback", "main.go")
	g.AddNode(&basetypes.Node{
		ID: paramID, Kind: basetypes.KindParam, Name: "callback",
		FilePath: "main.go", StartLine: 17, StartCol: 8, EndLine: 17, Language: "go",
	})
	pos := token.Position{Filename: "/repo/main.go", Line: 17}
	got, _ := findContainingFunc(context.Background(), g, "/repo", pos)
	require.NotNil(t, got)
	assert.Equal(t, closureID, got.ID)
	// Line 19 is outside the closure but inside Inner.
	pos.Line = 19
	got, _ = findContainingFunc(context.Background(), g, "/repo", pos)
	require.NotNil(t, got)
	assert.Equal(t, goTestNodeID(basetypes.KindMethod, "Inner", "main.go"), got.ID)
	// Line 25 is inside Outer only.
	pos.Line = 25
	got, _ = findContainingFunc(context.Background(), g, "/repo", pos)
	require.NotNil(t, got)
	assert.Equal(t, goTestNodeID(basetypes.KindFunction, "Outer", "main.go"), got.ID)
	// Line 5 is in neither.
	pos.Line = 5
	got, _ = findContainingFunc(context.Background(), g, "/repo", pos)
	assert.Nil(t, got)
	pos.Line = 17
	pos.Column = 20
	owner, err := findDeclarationOwnerAtPosition(context.Background(), g, "/repo", pos)
	require.NoError(t, err)
	require.NotNil(t, owner)
	assert.Equal(t, paramID, owner.ID)
}
func TestGoAnalysis_InferEdgeKindFromObj(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	// Construct minimal go/types objects via a real package load so we get
	// real *types.Func / *types.TypeName / *types.Var / *types.Const values.
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/kindtest")
	writeFile(t, root, "main.go", `package main

const Pi = 3.14

var Counter int

type Widget struct{}

func Make() *Widget {
	return &Widget{}
}
`)
	p := newTestProvider(t)
	pkgs, _, err := p.loadPackages(root)
	require.NoError(t, err)
	require.NotEmpty(t, pkgs)
	var pi, counter, widget, make_ types.Object
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for _, obj := range pkg.TypesInfo.Defs {
			if obj == nil {
				continue
			}
			switch obj.Name() {
			case "Pi":
				pi = obj
			case "Counter":
				counter = obj
			case "Widget":
				widget = obj
			case "Make":
				make_ = obj
			}
		}
	}
	require.NotNil(t, pi)
	require.NotNil(t, counter)
	require.NotNil(t, widget)
	require.NotNil(t, make_)
	assert.Equal(t, basetypes.EdgeCalls, primaryEdgeKindForObject(make_))
	assert.Equal(t, basetypes.EdgeReferences, primaryEdgeKindForObject(widget))
	assert.Equal(t, basetypes.EdgeReads, primaryEdgeKindForObject(counter))
	assert.Equal(t, basetypes.EdgeReads, primaryEdgeKindForObject(pi))
}
func TestGoAnalysis_LoadPackages_Smoke(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	twoPackageCallerFixture(t, root)
	p := newTestProvider(t)
	pkgs, fset, err := p.loadPackages(root)
	require.NoError(t, err)
	require.NotEmpty(t, pkgs)
	require.NotNil(t, fset)
	var sawA, sawB bool
	for _, pkg := range pkgs {
		require.NotNil(t, pkg.TypesInfo, "every returned package must have TypesInfo")
		switch pkg.PkgPath {
		case "example.com/test/pkg/a":
			sawA = true
		case "example.com/test/pkg/b":
			sawB = true
		}
	}
	assert.True(t, sawA, "expected pkg a to be loaded")
	assert.True(t, sawB, "expected pkg b to be loaded")
}

// TestGoAnalysis_LoadPackagesWithoutModule verifies GOPATH-mode loading and interface analysis without module metadata.
func TestGoAnalysis_LoadPackagesWithoutModule(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeFile(t, root, "contract.go", `package example

type Greeter interface {
	Greet() string
}
`)
	writeFile(t, root, "implementation.go", `package example

import "fmt"

type EnglishGreeter struct{}

func (EnglishGreeter) Greet() string {
	return fmt.Sprint("hello")
}
`)
	p := newTestProvider(t)
	loaded, err := p.loadPackagesWithDiagnostics(root)
	require.NoError(t, err)
	require.NotEmpty(t, loaded.pkgs)
	assert.Equal(t, gopathLoadStrategy, loaded.strategy, "fixture root %q, module context %t, GOWORK %q", root, hasModuleContext(root), os.Getenv(goWorkEnvironment))
	assert.Empty(t, loaded.diagnostics)
	var objToNode = make(map[types.Object]string)
	var interfaceType *types.Interface
	var concreteType types.Type
	for _, pkg := range loaded.pkgs {
		for _, obj := range pkg.TypesInfo.Defs {
			tn, ok := obj.(*types.TypeName)
			if !ok {
				continue
			}
			switch tn.Name() {
			case "Greeter":
				interfaceType, _ = tn.Type().Underlying().(*types.Interface)
				objToNode[obj] = goTestNodeID(basetypes.KindInterface, "Greeter", "contract.go")
			case "EnglishGreeter":
				concreteType = tn.Type()
				objToNode[obj] = goTestNodeID(basetypes.KindType, "EnglishGreeter", "implementation.go")
			}
		}
	}
	require.NotNil(t, interfaceType)
	require.NotNil(t, concreteType)
	assert.True(t, types.Implements(concreteType, interfaceType))
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindInterface, "Greeter", "contract.go"), Kind: basetypes.KindInterface, Name: "Greeter",
		FilePath: "contract.go", StartLine: 3, EndLine: 5, Language: basetypes.LanguageGo,
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "EnglishGreeter", "implementation.go"), Kind: basetypes.KindType, Name: "EnglishGreeter",
		FilePath: "implementation.go", StartLine: 5, EndLine: 5, Language: basetypes.LanguageGo,
	})
	result, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	assert.Empty(t, result.Diagnostics)
	assert.NotNil(t, findImplementationEdge(g, goTestNodeID(basetypes.KindType, "EnglishGreeter", "implementation.go"), goTestNodeID(basetypes.KindInterface, "Greeter", "contract.go")))
}

// TestGoAnalysis_LoadPackagesWithoutModuleReportsFailure verifies that load errors remain observable.
func TestGoAnalysis_LoadPackagesWithoutModuleReportsFailure(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeFile(t, root, "broken.go", `package example

func Broken( {
`)
	p := newTestProvider(t)
	loaded, err := p.loadPackagesWithDiagnostics(root)
	require.NoError(t, err)
	assert.NotEmpty(t, loaded.pkgs)
	assert.Equal(t, gopathLoadStrategy, loaded.strategy, "fixture root %q, module context %t, GOWORK %q", root, hasModuleContext(root), os.Getenv(goWorkEnvironment))
	assert.NotEmpty(t, loaded.diagnostics)
	assert.Contains(t, loaded.diagnostics[0], "go package error")
	assert.False(t, fileExists(filepath.Join(root, "go.mod")))
}
func findImplementationEdge(g *graph_memory.MemoryStore, from, to string) *basetypes.Edge {
	for _, edge := range testgraph.OutEdges(context.Background(), g, from) {
		if edge.Kind == basetypes.EdgeImplements && edge.To == to {
			return edge
		}
	}
	return nil
}
func TestGoAnalysis_ConfirmsCallEdge(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	twoPackageCallerFixture(t, root)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Hello", "pkg/a/a.go"), Kind: basetypes.KindFunction, Name: "Hello",
		FilePath: "pkg/a/a.go", StartLine: 3, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Caller", "pkg/b/b.go"), Kind: basetypes.KindFunction, Name: "Caller",
		FilePath: "pkg/b/b.go", StartLine: 5, EndLine: 7, Language: "go",
	})
	// Pre-seed an INFERRED call edge that go-typecheck should confirm.
	g.AddEdge(&basetypes.Edge{
		From: goTestNodeID(basetypes.KindFunction, "Caller", "pkg/b/b.go"), To: goTestNodeID(basetypes.KindFunction, "Hello", "pkg/a/a.go"), Kind: basetypes.EdgeCalls,
		SourceFile: "pkg/b/b.go", Line: 6, SourceCol: 9, Origin: basetypes.OriginASTInferred,
	})
	p := newTestProvider(t)
	result, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.Equal(t, 2, result.SymbolsCovered, "should map Hello and Caller exactly")
	assert.Equal(t, 1, result.EdgesConfirmed, "the INFERRED Caller→Hello edge must be confirmed")
	// Verify the edge was upgraded in place.
	edges := testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Caller", "pkg/b/b.go"))
	require.NotEmpty(t, edges)
	var confirmed *basetypes.Edge
	for _, e := range edges {
		if e.To == goTestNodeID(basetypes.KindFunction, "Hello", "pkg/a/a.go") && e.Kind == basetypes.EdgeCalls {
			confirmed = e
			break
		}
	}
	require.NotNil(t, confirmed, "expected the call edge to still exist")
	assert.Equal(t, 1.0, basetypes.OriginScore(confirmed.Origin))
	assert.Equal(t, basetypes.OriginLSPResolved, confirmed.Origin,
		"call edges resolved by go/types should land at lsp_resolved")
	require.NotNil(t, confirmed.Meta)
	assert.Equal(t, "go-typecheck", confirmed.Meta[basetypes.MetaSemanticSource])
}
func TestGoAnalysis_AddsMissingCallEdge(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	twoPackageCallerFixture(t, root)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Hello", "pkg/a/a.go"), Kind: basetypes.KindFunction, Name: "Hello",
		FilePath: "pkg/a/a.go", StartLine: 3, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "Caller", "pkg/b/b.go"), Kind: basetypes.KindFunction, Name: "Caller",
		FilePath: "pkg/b/b.go", StartLine: 5, EndLine: 7, Language: "go",
	})
	// No pre-seeded edge — the provider must discover the call.
	p := newTestProvider(t)
	result, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	require.Equal(t, 1, result.EdgesAdded, "the missing Caller→Hello edge must be added")
	edges := testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindFunction, "Caller", "pkg/b/b.go"))
	var added *basetypes.Edge
	for _, e := range edges {
		if e.To == goTestNodeID(basetypes.KindFunction, "Hello", "pkg/a/a.go") && e.Kind == basetypes.EdgeCalls {
			added = e
			break
		}
	}
	require.NotNil(t, added, "expected a new call edge to be added")
	assert.Equal(t, 1.0, basetypes.OriginScore(added.Origin))
	assert.Equal(t, basetypes.OriginLSPResolved, added.Origin)
	require.NotNil(t, added.Meta)
	assert.Equal(t, "go-typecheck", added.Meta[basetypes.MetaSemanticSource])
}
func TestGoAnalysis_DetectsInterfaceImplementation(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/iface")
	writeFile(t, root, "main.go", `package main

type Greeter interface {
	Greet() string
}

type EnglishGreeter struct{}

func (e EnglishGreeter) Greet() string {
	return "hello"
}
`)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindInterface, "Greeter", "main.go"), Kind: basetypes.KindInterface, Name: "Greeter",
		FilePath: "main.go", StartLine: 3, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "EnglishGreeter", "main.go"), Kind: basetypes.KindType, Name: "EnglishGreeter",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "Greet", "main.go"), Kind: basetypes.KindMethod, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 11, Language: "go",
	})
	p := newTestProvider(t)
	result, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, result.EdgesAdded, 1, "the EnglishGreeter→Greeter implements edge and any reference edges must be added")
	edges := testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindType, "EnglishGreeter", "main.go"))
	var impl *basetypes.Edge
	for _, e := range edges {
		if e.To == goTestNodeID(basetypes.KindInterface, "Greeter", "main.go") && e.Kind == basetypes.EdgeImplements {
			impl = e
			break
		}
	}
	require.NotNil(t, impl, "expected EdgeImplements from EnglishGreeter to Greeter")
	assert.Equal(t, basetypes.OriginScore(basetypes.OriginLSPDispatch), basetypes.OriginScore(impl.Origin))
	assert.Equal(t, basetypes.OriginLSPDispatch, impl.Origin,
		"implements edges should land at lsp_dispatch (one step from literal target)")
}

// TestEnrichImplementsRemovesInvalidMethodSetCandidate removes only a proven-invalid inferred edge.
func TestEnrichImplementsRemovesInvalidMethodSetCandidate(t *testing.T) {
	pkg := types.NewPackage("example.com/methodset", "methodset")
	stringType := types.Typ[types.String]
	errorType := types.Universe.Lookup("error").Type()
	params := types.NewTuple(types.NewVar(token.NoPos, pkg, "value", stringType))
	results := types.NewTuple(types.NewVar(token.NoPos, pkg, "", errorType))
	shellName := types.NewTypeName(token.NoPos, pkg, "Shell", nil)
	shellType := types.NewNamed(shellName, types.NewStruct(nil, nil), nil)
	receiver := types.NewVar(token.NoPos, pkg, "shell", shellType)
	shellSignature := types.NewSignatureType(receiver, nil, nil, params, results, false)
	shellType.AddMethod(types.NewFunc(token.NoPos, pkg, "Run", shellSignature))

	interfaceParams := types.NewTuple(types.NewVar(token.NoPos, pkg, "ctx", types.Typ[types.Int]))
	interfaceMethod := types.NewFunc(token.NoPos, pkg, "Run", types.NewSignatureType(nil, nil, nil, interfaceParams, results, false))
	interfaceType := types.NewInterfaceType([]*types.Func{interfaceMethod}, nil).Complete()
	runnerName := types.NewTypeName(token.NoPos, pkg, "Runner", nil)
	_ = types.NewNamed(runnerName, interfaceType, nil)

	store := graph_memory.New()
	shellNode := &basetypes.Node{ID: "shell-node", Kind: basetypes.KindType, Name: "Shell", Language: basetypes.LanguageGo}
	runnerNode := &basetypes.Node{ID: "runner-node", Kind: basetypes.KindInterface, Name: "Runner", Language: basetypes.LanguageGo}
	require.NoError(t, store.AddNodeContext(t.Context(), shellNode))
	require.NoError(t, store.AddNodeContext(t.Context(), runnerNode))
	require.NoError(t, store.AddEdgeContext(t.Context(), &basetypes.Edge{From: "shell-node", To: "runner-node", Kind: basetypes.EdgeImplements,
		Origin: basetypes.OriginASTInferred, Meta: basetypes.RelationSubtypeMeta(basetypes.RelationSubtypeInferredMethodSet)}))
	provider := NewProvider(false, nil)
	confirmed, err := provider.enrichImplements(t.Context(), store, nil, map[types.Object]*basetypes.Node{shellName: shellNode, runnerName: runnerNode})
	require.NoError(t, err)
	require.Zero(t, confirmed)
	for _, edge := range testgraph.OutEdges(t.Context(), store, "shell-node") {
		require.NotEqual(t, basetypes.EdgeImplements, edge.Kind)
	}
}

func TestGoAnalysis_NoFalseImplementsForUnrelatedTypes(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/unrelated")
	writeFile(t, root, "main.go", `package main

type Reader interface {
	Read() string
}

type Counter struct{}

func (c Counter) Increment() int {
	return 1
}
`)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindInterface, "Reader", "main.go"), Kind: basetypes.KindInterface, Name: "Reader",
		FilePath: "main.go", StartLine: 3, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindType, "Counter", "main.go"), Kind: basetypes.KindType, Name: "Counter",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindMethod, "Increment", "main.go"), Kind: basetypes.KindMethod, Name: "Increment",
		FilePath: "main.go", StartLine: 9, EndLine: 11, Language: "go",
	})
	p := newTestProvider(t)
	_, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	for _, e := range testgraph.OutEdges(context.Background(), g, goTestNodeID(basetypes.KindType, "Counter", "main.go")) {
		if e.Kind == basetypes.EdgeImplements && e.To == goTestNodeID(basetypes.KindInterface, "Reader", "main.go") {
			t.Fatalf("Counter does not implement Reader; provider must not synthesize this edge")
		}
	}
}
func TestGoAnalysis_EnrichesNodeMeta(t *testing.T) {
	t.Parallel()
	skipGoAnalysisIntegration(t)
	root := resolvedTempDir(t)
	writeGoMod(t, root, "example.com/meta")
	writeFile(t, root, "main.go", `package main

func F() (int, error) {
	return 0, nil
}
`)
	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: goTestNodeID(basetypes.KindFunction, "F", "main.go"), Kind: basetypes.KindFunction, Name: "F",
		FilePath: "main.go", StartLine: 3, EndLine: 5, Language: "go",
	})
	p := newTestProvider(t)
	result, err := p.Enrich(context.Background(), g, root)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, result.NodesEnriched, 1, "F should have semantic_type enriched")
	node := testgraph.Node(context.Background(), g, goTestNodeID(basetypes.KindFunction, "F", "main.go"))
	require.NotNil(t, node)
	require.NotNil(t, node.Meta)
	semType, ok := node.Meta[basetypes.MetaSemanticType].(string)
	require.True(t, ok, "semantic_type should be populated as a string")
	assert.Contains(t, semType, "func", "semantic_type should describe a function type")
	retType, ok := node.Meta[basetypes.MetaReturnType].(string)
	require.True(t, ok, "return_type should be populated for funcs")
	assert.Contains(t, retType, "int")
	assert.Contains(t, retType, "error")
	assert.Equal(t, "go-typecheck", node.Meta[basetypes.MetaSemanticSource])
}

func goTestNodeID(kind basetypes.NodeKind, name, filePath string) string {
	return basetypes.ToNode{NodeKind: kind, Name: name, FilePath: filePath, Language: basetypes.LanguageGo, IsResolved: true}.InitToNodeID()
}
