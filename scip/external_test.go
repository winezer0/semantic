package scip

import (
	"context"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	graph_memory "github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/testgraph"
	"testing"
)

func wantExternalNodeID(kind basetypes.NodeKind, name, pkgPath, lang string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   kind,
		Name:       name,
		FilePath:   externalFilePath(lang, pkgPath),
		PkgName:    pkgPath,
		Language:   lang,
		IsResolved: true,
	}).ToNodeID()
}
func wantModuleNodeID(lang, modulePath string) string {
	return basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName(modulePath),
		FilePath:   externalFilePath(lang, modulePath),
		PkgName:    modulePath,
		Language:   lang,
		IsResolved: true,
	}).ToNodeID()
}
func TestParseSCIPExternalSymbol(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		symbol     string
		wantPkg    string
		wantSymbol string
	}{
		// Go — gomod module.
		{name: "Go function", symbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", wantPkg: "github.com/foo/bar", wantSymbol: "Foo"},
		{name: "Go method", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Graph.AddNode().", wantPkg: "github.com/foo/bar", wantSymbol: "AddNode"},
		{name: "Go field", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Node#Kind.", wantPkg: "github.com/foo/bar", wantSymbol: "Kind"},
		// Python — PyPI.
		{name: "Python function", symbol: "scip-python pypi requests 2.31.0 requests.Session.send().", wantPkg: "requests", wantSymbol: "send"},
		{name: "Python class", symbol: "scip-python pypi flask 2.3.0 flask.Flask.", wantPkg: "flask", wantSymbol: "Flask"},
		{name: "Python top-level", symbol: "scip-python pypi numpy 1.24.0 numpy.ndarray.reshape().", wantPkg: "numpy", wantSymbol: "reshape"},
		// TypeScript — npm.
		{name: "TS function", symbol: "scip-typescript npm lodash 4.17.0 _.debounce().", wantPkg: "lodash", wantSymbol: "debounce"},
		{name: "TS component", symbol: "scip-typescript npm react 18.0.0 React.Component.setState().", wantPkg: "react", wantSymbol: "setState"},
		{name: "TS scoped package", symbol: "scip-typescript npm @angular/core 18.0.0 Component/ngOnInit().", wantPkg: "@angular/core", wantSymbol: "ngOnInit"},
		// Java — Maven.
		{name: "Java static method", symbol: "scip-java maven com.google.guava/guava 31.0.0 com.google.common.collect.ImmutableList.of().", wantPkg: "com.google.guava/guava", wantSymbol: "of"},
		{name: "Java method", symbol: "scip-java maven org.springframework/spring-core 6.0.0 org.springframework.web.HttpRequestHandler#handleRequest.", wantPkg: "org.springframework/spring-core", wantSymbol: "handleRequest"},
		// C# — NuGet.
		{name: "C# static method", symbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonConvert.SerializeObject().", wantPkg: "Newtonsoft.Json", wantSymbol: "SerializeObject"},
		{name: "C# generic method", symbol: "scip-dotnet nuget System.Text.Json 8.0.0 System.Text.Json.JsonSerializer.Deserialize().", wantPkg: "System.Text.Json", wantSymbol: "Deserialize"},
		// Rust — crates.io.
		{name: "Rust trait method", symbol: "scip-rust crate serde 1.0.0 serde.Serialize.serialize().", wantPkg: "serde", wantSymbol: "serialize"},
		{name: "Rust function", symbol: "scip-rust crate tokio 1.30.0 tokio::runtime::Runtime.block_on().", wantPkg: "tokio", wantSymbol: "block_on"},
		// Ruby — RubyGems.
		{name: "Ruby method", symbol: "scip-ruby gem rails 7.1.0 Rails::Application.routes().", wantPkg: "rails", wantSymbol: "routes"},
		// C/C++ — scip-clang.
		{name: "C++ function", symbol: "scip-clang conan boost 1.84.0 boost::filesystem::path.extension().", wantPkg: "boost", wantSymbol: "extension"},
		// Dart — pub.
		{name: "Dart function", symbol: "scip-dart pub flutter 3.16.0 flutter/material/Widget.build().", wantPkg: "flutter", wantSymbol: "build"},
		// PHP — Composer.
		{name: "PHP method", symbol: "scip-php composer symfony/http-kernel 6.4.0 Symfony\\Component\\HttpKernel\\HttpKernel.handle().", wantPkg: "symfony/http-kernel", wantSymbol: "handle"},
		// Edge cases.
		{name: "empty symbol", symbol: "", wantPkg: "", wantSymbol: ""},
		{name: "too few parts", symbol: "scip-go gomod pkg", wantPkg: "", wantSymbol: ""},
		{name: "no symbol path", symbol: "scip-go gomod github.com/foo/bar v1.0.0", wantPkg: "", wantSymbol: ""},
	}
	for _, tt := range tests {
		gotPkg, gotSym := parseSCIPExternalSymbol(tt.symbol)
		assert.Equal(t, tt.wantPkg, gotPkg, "TestParseSCIPExternalSymbol[%s]: pkgPath", tt.name)
		assert.Equal(t, tt.wantSymbol, gotSym, "TestParseSCIPExternalSymbol[%s]: symName", tt.name)
	}
}
func TestExtractModuleFromSCIPSymbol(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		symbol string
		want   string
	}{
		{name: "Go module", symbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", want: "github.com/foo/bar"},
		{name: "Python package", symbol: "scip-python pypi requests 2.31.0 requests.get().", want: "requests"},
		{name: "npm package", symbol: "scip-typescript npm lodash 4.17.0 _.debounce().", want: "lodash"},
		{name: "Maven artifact", symbol: "scip-java maven com.google.guava/guava 31.0.0 ImmutableList.of().", want: "com.google.guava/guava"},
		{name: "empty", symbol: "", want: ""},
		{name: "too few parts", symbol: "scip-go gomod", want: ""},
	}
	for _, tt := range tests {
		got := extractModuleFromSCIPSymbol(tt.symbol)
		assert.Equal(t, tt.want, got, "TestExtractModuleFromSCIPSymbol[%s]", tt.name)
	}
}
func TestExternalNodeID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		lang    string
		pkgPath string
		symName string
		kind    basetypes.NodeKind
		want    string
	}{
		{name: "Go function", lang: "go", pkgPath: "github.com/foo/bar", symName: "Foo", kind: basetypes.KindFunction,
			want: wantExternalNodeID(basetypes.KindFunction, "Foo", "github.com/foo/bar", "go")},
		{name: "Python function", lang: "python", pkgPath: "requests", symName: "get", kind: basetypes.KindFunction,
			want: wantExternalNodeID(basetypes.KindFunction, "get", "requests", "python")},
		{name: "TS function", lang: "typescript", pkgPath: "lodash", symName: "debounce", kind: basetypes.KindFunction,
			want: wantExternalNodeID(basetypes.KindFunction, "debounce", "lodash", "typescript")},
		{name: "Java class", lang: "java", pkgPath: "com.google.guava/guava", symName: "ImmutableList", kind: basetypes.KindFunction,
			want: wantExternalNodeID(basetypes.KindFunction, "ImmutableList", "com.google.guava/guava", "java")},
		{name: "C# method", lang: "csharp", pkgPath: "Newtonsoft.Json", symName: "SerializeObject", kind: basetypes.KindFunction,
			want: wantExternalNodeID(basetypes.KindFunction, "SerializeObject", "Newtonsoft.Json", "csharp")},
		{name: "empty pkgPath", lang: "go", pkgPath: "", symName: "Foo", want: ""},
		{name: "empty symName", lang: "go", pkgPath: "fmt", symName: "", want: ""},
	}
	for _, tt := range tests {
		got := externalNodeID(tt.lang, tt.pkgPath, tt.symName, tt.kind)
		assert.Equal(t, tt.want, got, "TestExternalNodeID[%s]", tt.name)
	}
}
func TestModuleNodeID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		lang       string
		modulePath string
		want       string
	}{
		{name: "Go module", lang: "go", modulePath: "github.com/foo/bar", want: wantModuleNodeID("go", "github.com/foo/bar")},
		{name: "PyPI package", lang: "python", modulePath: "requests", want: wantModuleNodeID("python", "requests")},
		{name: "npm package", lang: "typescript", modulePath: "lodash", want: wantModuleNodeID("typescript", "lodash")},
	}
	for _, tt := range tests {
		got := externalModuleTarget(tt.lang, tt.modulePath).ToNodeID()
		assert.Equal(t, tt.want, got, "TestModuleNodeID[%s]", tt.name)
	}
}
func TestKindForExternalSymbol(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		symName    string
		fullSymbol string // Full SCIP symbol identifier (space-delimited).
		wantKind   basetypes.NodeKind
	}{
		// Functions/methods (with "()." suffix).
		{name: "Go function", symName: "Foo", fullSymbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", wantKind: basetypes.KindFunction},
		{name: "Python method", symName: "send", fullSymbol: "scip-python pypi requests 2.31.0 requests.Session.send().", wantKind: basetypes.KindFunction},
		{name: "JS function", symName: "debounce", fullSymbol: "scip-typescript npm lodash 4.17.0 _.debounce().", wantKind: basetypes.KindFunction},
		{name: "C# static method", symName: "SerializeObject", fullSymbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonConvert.SerializeObject().", wantKind: basetypes.KindFunction},
		{name: "Rust trait method", symName: "serialize", fullSymbol: "scip-rust crate serde 1.0.0 serde.Serialize.serialize().", wantKind: basetypes.KindFunction},
		// Types/fields (with "#").
		{name: "Go field", symName: "Kind", fullSymbol: "scip-go gomod github.com/foo/bar v1.0.0 Node#Kind.", wantKind: basetypes.KindType},
		{name: "C# property", symName: "Settings", fullSymbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 JsonSerializer#Settings.", wantKind: basetypes.KindType},
		// No call suffix — fallback to KindFunction.
		{name: "Python class", symName: "Flask", fullSymbol: "scip-python pypi flask 2.3.0 flask.Flask.", wantKind: basetypes.KindFunction},
		{name: "Go type name via dot", symName: "HandlerFunc", fullSymbol: "scip-go gomod net/http v1.0.0 http.HandlerFunc.", wantKind: basetypes.KindFunction},
	}
	for _, tt := range tests {
		got := kindForExternalSymbol(tt.symName, tt.fullSymbol)
		assert.Equal(t, tt.wantKind, got, "TestKindForExternalSymbol[%s]", tt.name)
	}
}
func TestExternalFilePath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		lang    string
		pkgPath string
		want    string
	}{
		{name: "Go package", lang: "go", pkgPath: "github.com/foo/bar", want: "ext::go::github.com/foo/bar"},
		{name: "Python package", lang: "python", pkgPath: "requests", want: "ext::python::requests"},
		{name: "npm package", lang: "typescript", pkgPath: "lodash", want: "ext::typescript::lodash"},
		{name: "empty pkgPath", lang: "go", pkgPath: "", want: ""},
	}
	for _, tt := range tests {
		got := externalFilePath(tt.lang, tt.pkgPath)
		assert.Equal(t, tt.want, got, "TestExternalFilePath[%s]", tt.name)
	}
}
func TestEnsureExternalNode_CreatesNodeWithModuleAndEdge(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	symbol := "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo()."
	nodeID, _ := ensureExternalNode(context.Background(), g, symbol, "go", "scip-go")
	// Should return a non-empty node ID (unified ToNode format).
	require.NotEmpty(t, nodeID, "external node ID must not be empty")
	expectedID := basetypes.CanonicalExternalTarget(basetypes.ToNode{
		NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "github.com/foo/bar",
		FilePath: "ext::go::github.com/foo/bar", Language: "go", IsResolved: true,
	}).ToNodeID()
	assert.Equal(t, expectedID, nodeID)
	// Verify the external symbol node.
	node := testgraph.Node(context.Background(), g, nodeID)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindFunction, node.Kind)
	assert.Equal(t, "Foo", node.Name)
	assert.Equal(t, "go", node.Language)
	assert.Equal(t, "ext::go::github.com/foo/bar", node.FilePath)
	require.NotNil(t, node.Meta)
	assert.Equal(t, basetypes.ModuleDependency, node.ModuleClass)
	assert.Equal(t, basetypes.ResolutionExternal, node.ResolutionState)
	assert.Equal(t, "scip-go", node.Meta[basetypes.MetaSemanticSource])
	assert.Equal(t, symbol, node.Meta[basetypes.MetaSCIPSymbol])
	// Verify the module node.
	moduleNode := testgraph.Node(context.Background(), g, wantModuleNodeID("go", "github.com/foo/bar"))
	require.NotNil(t, moduleNode)
	assert.Equal(t, basetypes.KindModule, moduleNode.Kind)
	assert.Equal(t, "bar", moduleNode.Name)
	assert.Equal(t, "github.com/foo/bar", moduleNode.QualName)
	// Verify the EdgeDependsOnModule edge.
	edges := testgraph.OutEdges(context.Background(), g, nodeID)
	require.Len(t, edges, 1, "must have exactly one edge: DependsOnModule")
	assert.Equal(t, basetypes.EdgeDependsOnModule, edges[0].Kind)
	assert.Equal(t, moduleNode.ID, edges[0].To)
	assert.Equal(t, 1.0, basetypes.OriginScore(edges[0].Origin))
}
func TestEnsureExternalNode_Idempotent(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	symbol := "scip-python pypi requests 2.31.0 requests.Session.send()."
	id1, _ := ensureExternalNode(context.Background(), g, symbol, "python", "scip-python")
	id2, _ := ensureExternalNode(context.Background(), g, symbol, "python", "scip-python")
	// Same symbol returns the same ID.
	assert.Equal(t, id1, id2)
	// Node is created only once.
	node := testgraph.Node(context.Background(), g, id1)
	require.NotNil(t, node)
	assert.Equal(t, "send", node.Name)
	// Module node is also created only once.
	moduleNode := testgraph.Node(context.Background(), g, wantModuleNodeID("python", "requests"))
	require.NotNil(t, moduleNode)
	// Only one edge as well.
	edges := testgraph.OutEdges(context.Background(), g, id1)
	assert.Len(t, edges, 1)
}
func TestEnsureExternalNode_MultipleLanguages(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	// Go external symbol.
	goID, _ := ensureExternalNode(context.Background(), g, "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", "go", "scip-go")
	// Python external symbol.
	pyID, _ := ensureExternalNode(context.Background(), g, "scip-python pypi requests 2.31.0 requests.get().", "python", "scip-python")
	// TypeScript external symbol.
	tsID, _ := ensureExternalNode(context.Background(), g, "scip-typescript npm lodash 4.17.0 _.debounce().", "typescript", "scip-typescript")
	// Their node IDs do not conflict with each other (using ToNode unified format).
	goExpected := wantExternalNodeID(basetypes.KindFunction, "Foo", "github.com/foo/bar", "go")
	pyExpected := wantExternalNodeID(basetypes.KindFunction, "get", "requests", "python")
	tsExpected := wantExternalNodeID(basetypes.KindFunction, "debounce", "lodash", "typescript")
	assert.Equal(t, goExpected, goID)
	assert.Equal(t, pyExpected, pyID)
	assert.Equal(t, tsExpected, tsID)
	// Their module nodes also do not conflict with each other.
	assert.NotNil(t, testgraph.Node(context.Background(), g, wantModuleNodeID("go", "github.com/foo/bar")))
	assert.NotNil(t, testgraph.Node(context.Background(), g, wantModuleNodeID("python", "requests")))
	assert.NotNil(t, testgraph.Node(context.Background(), g, wantModuleNodeID("typescript", "lodash")))
	// Total nodes: 3 external symbols + 3 modules = 6.
	all := testgraph.AllNodes(context.Background(), g)
	assert.Len(t, all, 6)
}
func TestEnsureExternalNode_InvalidSymbolReturnsEmpty(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	// Invalid symbol returns empty string.
	id, _ := ensureExternalNode(context.Background(), g, "", "go", "scip-go")
	assert.Empty(t, id)
	id, _ = ensureExternalNode(context.Background(), g, "scip-go gomod", "go", "scip-go")
	assert.Empty(t, id)
	id, _ = ensureExternalNode(context.Background(), g, "scip-go gomod pkg v1.0.0", "go", "scip-go")
	assert.Empty(t, id)
	// No nodes were created.
	assert.Empty(t, testgraph.AllNodes(context.Background(), g))
}
func TestEnsureModuleNode(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	mid, _ := ensureModuleNode(context.Background(), g, "github.com/foo/bar", "go", "scip-go")
	assert.Equal(t, wantModuleNodeID("go", "github.com/foo/bar"), mid)
	node := testgraph.Node(context.Background(), g, mid)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindModule, node.Kind)
	assert.Equal(t, "bar", node.Name)
	assert.Equal(t, "github.com/foo/bar", node.QualName)
	assert.Equal(t, "go", node.Language)
	assert.Equal(t, "ext::go::github.com/foo/bar", node.FilePath)
	require.NotNil(t, node.Meta)
	assert.Equal(t, "go", node.Meta[basetypes.MetaEcosystem])
	assert.Equal(t, "github.com/foo/bar", node.Meta[basetypes.MetaPath])
}
func TestEnsureModuleNode_Idempotent(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	mid1, _ := ensureModuleNode(context.Background(), g, "lodash", "typescript", "scip-typescript")
	mid2, _ := ensureModuleNode(context.Background(), g, "lodash", "typescript", "scip-typescript")
	assert.Equal(t, mid1, mid2)
	assert.Len(t, testgraph.AllNodes(context.Background(), g), 1)
}
func TestEnsureModuleNode_EmptyPathReturnsEmpty(t *testing.T) {
	t.Parallel()
	g := graph_memory.New()
	id, _ := ensureModuleNode(context.Background(), g, "", "go", "scip-go")
	assert.Empty(t, id)
	assert.Empty(t, testgraph.AllNodes(context.Background(), g))
}
func TestEnsureExternalNode_WithScalaKotlin(t *testing.T) {
	t.Parallel()
	// Verify that external symbols from JVM languages are also handled correctly.
	g := graph_memory.New()
	// Java (Maven).
	javaID, _ := ensureExternalNode(context.Background(), g, "scip-java maven com.google.guava/guava 31.0.0 com.google.common.collect.ImmutableList.of().", "java", "scip-java")
	javaExpected := wantExternalNodeID(basetypes.KindFunction, "of", "com.google.guava/guava", "java")
	assert.Equal(t, javaExpected, javaID)
	// Verify module node.
	mod := testgraph.Node(context.Background(), g, wantModuleNodeID("java", "com.google.guava/guava"))
	require.NotNil(t, mod)
	assert.Equal(t, "guava", mod.Name)
	// Verify external symbol node.
	node := testgraph.Node(context.Background(), g, javaID)
	require.NotNil(t, node)
	require.NotNil(t, node.Meta)
	assert.Equal(t, basetypes.ModuleDependency, node.ModuleClass)
	assert.Equal(t, basetypes.ResolutionExternal, node.ResolutionState)
}
func TestEnsureExternalNode_PythonClassNameHasFunctionKind(t *testing.T) {
	t.Parallel()
	// Python class names (e.g., flask.Flask.) don't contain "().", so
	// kindForExternalSymbol falls back to KindFunction. This is a known limitation.
	g := graph_memory.New()
	nodeID, _ := ensureExternalNode(context.Background(), g, "scip-python pypi flask 2.3.0 flask.Flask.", "python", "scip-python")
	pyFlaskExpected := wantExternalNodeID(basetypes.KindFunction, "Flask", "flask", "python")
	assert.Equal(t, pyFlaskExpected, nodeID)
	node := testgraph.Node(context.Background(), g, nodeID)
	require.NotNil(t, node)
	// Fallback to KindFunction, as SCIP does not distinguish between type and function.
	assert.Equal(t, basetypes.KindFunction, node.Kind)
}
func TestEnsureExternalNode_CSharpFieldHasTypeKind(t *testing.T) {
	t.Parallel()
	// C# properties/fields contain "#" symbols, should be inferred as KindType.
	g := graph_memory.New()
	nodeID, _ := ensureExternalNode(context.Background(), g, "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonSerializer#Settings.", "csharp", "scip-dotnet")
	csharpExpected := wantExternalNodeID(basetypes.KindType, "Settings", "Newtonsoft.Json", "csharp")
	assert.Equal(t, csharpExpected, nodeID)
	node := testgraph.Node(context.Background(), g, nodeID)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindType, node.Kind)
}
