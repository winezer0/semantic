package scip

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/codeindex/graph/graph_memory"
	"github.com/winezer0/parser/basetypes"
)

func TestParseSCIPExternalSymbol(t *testing.T) {
	tests := []struct {
		name       string
		symbol     string
		wantPkg    string
		wantSymbol string
	}{
		// Go — gomod 模块
		{name: "Go function", symbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", wantPkg: "github.com/foo/bar", wantSymbol: "Foo"},
		{name: "Go method", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Graph.AddNode().", wantPkg: "github.com/foo/bar", wantSymbol: "AddNode"},
		{name: "Go field", symbol: "scip-go gomod github.com/foo/bar v1.0.0 internal/graph/Node#Kind.", wantPkg: "github.com/foo/bar", wantSymbol: "Kind"},

		// Python — PyPI
		{name: "Python function", symbol: "scip-python pypi requests 2.31.0 requests.Session.send().", wantPkg: "requests", wantSymbol: "send"},
		{name: "Python class", symbol: "scip-python pypi flask 2.3.0 flask.Flask.", wantPkg: "flask", wantSymbol: "Flask"},
		{name: "Python top-level", symbol: "scip-python pypi numpy 1.24.0 numpy.ndarray.reshape().", wantPkg: "numpy", wantSymbol: "reshape"},

		// TypeScript — npm
		{name: "TS function", symbol: "scip-typescript npm lodash 4.17.0 _.debounce().", wantPkg: "lodash", wantSymbol: "debounce"},
		{name: "TS component", symbol: "scip-typescript npm react 18.0.0 React.Component.setState().", wantPkg: "react", wantSymbol: "setState"},
		{name: "TS scoped package", symbol: "scip-typescript npm @angular/core 18.0.0 Component/ngOnInit().", wantPkg: "@angular/core", wantSymbol: "ngOnInit"},

		// Java — Maven
		{name: "Java static method", symbol: "scip-java maven com.google.guava/guava 31.0.0 com.google.common.collect.ImmutableList.of().", wantPkg: "com.google.guava/guava", wantSymbol: "of"},
		{name: "Java method", symbol: "scip-java maven org.springframework/spring-core 6.0.0 org.springframework.web.HttpRequestHandler#handleRequest.", wantPkg: "org.springframework/spring-core", wantSymbol: "handleRequest"},

		// C# — NuGet
		{name: "C# static method", symbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonConvert.SerializeObject().", wantPkg: "Newtonsoft.Json", wantSymbol: "SerializeObject"},
		{name: "C# generic method", symbol: "scip-dotnet nuget System.Text.Json 8.0.0 System.Text.Json.JsonSerializer.Deserialize().", wantPkg: "System.Text.Json", wantSymbol: "Deserialize"},

		// Rust — crates.io
		{name: "Rust trait method", symbol: "scip-rust crate serde 1.0.0 serde.Serialize.serialize().", wantPkg: "serde", wantSymbol: "serialize"},
		{name: "Rust function", symbol: "scip-rust crate tokio 1.30.0 tokio::runtime::Runtime.block_on().", wantPkg: "tokio", wantSymbol: "block_on"},

		// Ruby — RubyGems
		{name: "Ruby method", symbol: "scip-ruby gem rails 7.1.0 Rails::Application.routes().", wantPkg: "rails", wantSymbol: "routes"},

		// C/C++ — scip-clang
		{name: "C++ function", symbol: "scip-clang conan boost 1.84.0 boost::filesystem::path.extension().", wantPkg: "boost", wantSymbol: "extension"},

		// Dart — pub
		{name: "Dart function", symbol: "scip-dart pub flutter 3.16.0 flutter/material/Widget.build().", wantPkg: "flutter", wantSymbol: "build"},

		// PHP — Composer
		{name: "PHP method", symbol: "scip-php composer symfony/http-kernel 6.4.0 Symfony\\Component\\HttpKernel\\HttpKernel.handle().", wantPkg: "symfony/http-kernel", wantSymbol: "handle"},

		// 边界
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
	tests := []struct {
		name    string
		lang    string
		pkgPath string
		symName string
		kind    basetypes.NodeKind
		want    string
	}{
		{name: "Go function", lang: "go", pkgPath: "github.com/foo/bar", symName: "Foo", kind: basetypes.KindFunction,
			want: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "github.com/foo/bar", Language: "go", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()},
		{name: "Python function", lang: "python", pkgPath: "requests", symName: "get", kind: basetypes.KindFunction,
			want: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "get", PkgName: "requests", Language: "python", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()},
		{name: "TS function", lang: "typescript", pkgPath: "lodash", symName: "debounce", kind: basetypes.KindFunction,
			want: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "debounce", PkgName: "lodash", Language: "typescript", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()},
		{name: "Java class", lang: "java", pkgPath: "com.google.guava/guava", symName: "ImmutableList", kind: basetypes.KindFunction,
			want: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "ImmutableList", PkgName: "com.google.guava/guava", Language: "java", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()},
		{name: "C# method", lang: "csharp", pkgPath: "Newtonsoft.Json", symName: "SerializeObject", kind: basetypes.KindFunction,
			want: basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "SerializeObject", PkgName: "Newtonsoft.Json", Language: "csharp", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()},
		{name: "empty pkgPath", lang: "go", pkgPath: "", symName: "Foo", want: ""},
		{name: "empty symName", lang: "go", pkgPath: "fmt", symName: "", want: ""},
	}
	for _, tt := range tests {
		got := externalNodeID(tt.lang, tt.pkgPath, tt.symName, tt.kind)
		assert.Equal(t, tt.want, got, "TestExternalNodeID[%s]", tt.name)
	}
}

func TestModuleNodeID(t *testing.T) {
	tests := []struct {
		name       string
		lang       string
		modulePath string
		want       string
	}{
		{name: "Go module", lang: "go", modulePath: "github.com/foo/bar", want: "NODE::[module]::[bar]::[]::[0]::[0]::[PkgName:github.com/foo/bar]::[Language:go]::[Source:import]"},
		{name: "PyPI package", lang: "python", modulePath: "requests", want: "NODE::[module]::[requests]::[]::[0]::[0]::[PkgName:requests]::[Language:python]::[Source:import]"},
		{name: "npm package", lang: "typescript", modulePath: "lodash", want: "NODE::[module]::[lodash]::[]::[0]::[0]::[PkgName:lodash]::[Language:typescript]::[Source:import]"},
	}
	for _, tt := range tests {
		got := moduleNodeID(tt.lang, tt.modulePath)
		assert.Equal(t, tt.want, got, "TestModuleNodeID[%s]", tt.name)
	}
}

func TestKindForExternalSymbol(t *testing.T) {
	tests := []struct {
		name       string
		symName    string
		fullSymbol string // 完整 SCIP 符号标识（空格分隔）
		wantKind   basetypes.NodeKind
	}{
		// 函数/方法（含 "()." 后缀）
		{name: "Go function", symName: "Foo", fullSymbol: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", wantKind: basetypes.KindFunction},
		{name: "Python method", symName: "send", fullSymbol: "scip-python pypi requests 2.31.0 requests.Session.send().", wantKind: basetypes.KindFunction},
		{name: "JS function", symName: "debounce", fullSymbol: "scip-typescript npm lodash 4.17.0 _.debounce().", wantKind: basetypes.KindFunction},
		{name: "C# static method", symName: "SerializeObject", fullSymbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonConvert.SerializeObject().", wantKind: basetypes.KindFunction},
		{name: "Rust trait method", symName: "serialize", fullSymbol: "scip-rust crate serde 1.0.0 serde.Serialize.serialize().", wantKind: basetypes.KindFunction},

		// 类型/字段（含 "#"）
		{name: "Go field", symName: "Kind", fullSymbol: "scip-go gomod github.com/foo/bar v1.0.0 Node#Kind.", wantKind: basetypes.KindType},
		{name: "C# property", symName: "Settings", fullSymbol: "scip-dotnet nuget Newtonsoft.Json 13.0.0 JsonSerializer#Settings.", wantKind: basetypes.KindType},

		// 无调用后缀 — 退路为 KindFunction
		{name: "Python class", symName: "Flask", fullSymbol: "scip-python pypi flask 2.3.0 flask.Flask.", wantKind: basetypes.KindFunction},
		{name: "Go type name via dot", symName: "HandlerFunc", fullSymbol: "scip-go gomod net/http v1.0.0 http.HandlerFunc.", wantKind: basetypes.KindFunction},
	}
	for _, tt := range tests {
		got := kindForExternalSymbol(tt.symName, tt.fullSymbol)
		assert.Equal(t, tt.wantKind, got, "TestKindForExternalSymbol[%s]", tt.name)
	}
}

func TestExternalFilePath(t *testing.T) {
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
	g := graph_memory.New()

	symbol := "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo()."
	nodeID := ensureExternalNode(g, symbol, "go", "scip-go")

	// 应返回非空节点 ID（统一 ToNode 格式）
	require.NotEmpty(t, nodeID, "external node ID must not be empty")
	expectedID := basetypes.ToNode{
		NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "github.com/foo/bar",
		Language: "go", Source: basetypes.SourceImport, IsResolved: true,
	}.ToNodeID()
	assert.Equal(t, expectedID, nodeID)

	// 验证外部符号节点
	node := g.GetNode(nodeID)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindFunction, node.Kind)
	assert.Equal(t, "Foo", node.Name)
	assert.Equal(t, "go", node.Language)
	assert.Equal(t, "ext::go::github.com/foo/bar", node.FilePath)
	require.NotNil(t, node.Meta)
	assert.Equal(t, true, node.Meta["is_external"])
	assert.Equal(t, "scip", node.Meta["origin"])
	assert.Equal(t, symbol, node.Meta["scip_symbol"])

	// 验证模块节点
	moduleNode := g.GetNode("NODE::[module]::[bar]::[]::[0]::[0]::[PkgName:github.com/foo/bar]::[Language:go]::[Source:import]")
	require.NotNil(t, moduleNode)
	assert.Equal(t, basetypes.KindModule, moduleNode.Kind)
	assert.Equal(t, "github.com/foo/bar", moduleNode.Name)

	// 验证 EdgeDependsOnModule 边
	edges := g.GetOutEdges(nodeID)
	require.Len(t, edges, 1, "must have exactly one edge: DependsOnModule")
	assert.Equal(t, basetypes.EdgeDependsOnModule, edges[0].Kind)
	assert.Equal(t, moduleNode.ID, edges[0].To)
	assert.Equal(t, 1.0, edges[0].Confidence)
	assert.Equal(t, "EXTRACTED", edges[0].ConfidenceLabel)
}

func TestEnsureExternalNode_Idempotent(t *testing.T) {
	g := graph_memory.New()

	symbol := "scip-python pypi requests 2.31.0 requests.Session.send()."
	id1 := ensureExternalNode(g, symbol, "python", "scip-python")
	id2 := ensureExternalNode(g, symbol, "python", "scip-python")

	// 同一符号返回相同的 ID
	assert.Equal(t, id1, id2)

	// 节点只创建一次
	node := g.GetNode(id1)
	require.NotNil(t, node)
	assert.Equal(t, "send", node.Name)

	// 模块节点也只创建一次
	moduleNode := g.GetNode("NODE::[module]::[requests]::[]::[0]::[0]::[PkgName:requests]::[Language:python]::[Source:import]")
	require.NotNil(t, moduleNode)

	// 边也只一条
	edges := g.GetOutEdges(id1)
	assert.Len(t, edges, 1)
}

func TestEnsureExternalNode_MultipleLanguages(t *testing.T) {
	g := graph_memory.New()

	// Go 外部符号
	goID := ensureExternalNode(g, "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().", "go", "scip-go")
	// Python 外部符号
	pyID := ensureExternalNode(g, "scip-python pypi requests 2.31.0 requests.get().", "python", "scip-python")
	// TypeScript 外部符号
	tsID := ensureExternalNode(g, "scip-typescript npm lodash 4.17.0 _.debounce().", "typescript", "scip-typescript")

	// 各自的节点 ID 互不冲突（使用 ToNode 统一格式）
	goExpected := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Foo", PkgName: "github.com/foo/bar", Language: "go", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	pyExpected := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "get", PkgName: "requests", Language: "python", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	tsExpected := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "debounce", PkgName: "lodash", Language: "typescript", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	assert.Equal(t, goExpected, goID)
	assert.Equal(t, pyExpected, pyID)
	assert.Equal(t, tsExpected, tsID)

	// 各自模块节点也互不冲突
	assert.NotNil(t, g.GetNode("NODE::[module]::[bar]::[]::[0]::[0]::[PkgName:github.com/foo/bar]::[Language:go]::[Source:import]"))
	assert.NotNil(t, g.GetNode("NODE::[module]::[requests]::[]::[0]::[0]::[PkgName:requests]::[Language:python]::[Source:import]"))
	assert.NotNil(t, g.GetNode("NODE::[module]::[lodash]::[]::[0]::[0]::[PkgName:lodash]::[Language:typescript]::[Source:import]"))

	// 总节点数：3 个外部符号 + 3 个模块 = 6
	all := g.AllNodes()
	assert.Len(t, all, 6)
}

func TestEnsureExternalNode_InvalidSymbolReturnsEmpty(t *testing.T) {
	g := graph_memory.New()

	// 无效符号返回空字符串
	assert.Empty(t, ensureExternalNode(g, "", "go", "scip-go"))
	assert.Empty(t, ensureExternalNode(g, "scip-go gomod", "go", "scip-go"))
	assert.Empty(t, ensureExternalNode(g, "scip-go gomod pkg v1.0.0", "go", "scip-go"))

	// 无任何节点被创建
	assert.Empty(t, g.AllNodes())
}

func TestEnsureModuleNode(t *testing.T) {
	g := graph_memory.New()

	mid := ensureModuleNode(g, "github.com/foo/bar", "go", "scip-go")
	assert.Equal(t, "NODE::[module]::[bar]::[]::[0]::[0]::[PkgName:github.com/foo/bar]::[Language:go]::[Source:import]", mid)

	node := g.GetNode(mid)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindModule, node.Kind)
	assert.Equal(t, "github.com/foo/bar", node.Name)
	assert.Equal(t, "go", node.Language)
	assert.Equal(t, "ext::go::github.com/foo/bar", node.FilePath)
	require.NotNil(t, node.Meta)
	assert.Equal(t, "go", node.Meta["ecosystem"])
	assert.Equal(t, "github.com/foo/bar", node.Meta["path"])
}

func TestEnsureModuleNode_Idempotent(t *testing.T) {
	g := graph_memory.New()

	mid1 := ensureModuleNode(g, "lodash", "typescript", "scip-typescript")
	mid2 := ensureModuleNode(g, "lodash", "typescript", "scip-typescript")

	assert.Equal(t, mid1, mid2)
	assert.Len(t, g.AllNodes(), 1)
}

func TestEnsureModuleNode_EmptyPathReturnsEmpty(t *testing.T) {
	g := graph_memory.New()
	assert.Empty(t, ensureModuleNode(g, "", "go", "scip-go"))
	assert.Empty(t, g.AllNodes())
}

func TestEnsureExternalNode_WithScalaKotlin(t *testing.T) {
	// 验证 JVM 生态语言的外部符号也能正确处理
	g := graph_memory.New()

	// Java (Maven)
	javaID := ensureExternalNode(g, "scip-java maven com.google.guava/guava 31.0.0 com.google.common.collect.ImmutableList.of().", "java", "scip-java")
	javaExpected := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "of", PkgName: "com.google.guava/guava", Language: "java", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	assert.Equal(t, javaExpected, javaID)

	// 验证模块节点
	mod := g.GetNode("NODE::[module]::[guava]::[]::[0]::[0]::[PkgName:com.google.guava/guava]::[Language:java]::[Source:import]")
	require.NotNil(t, mod)
	assert.Equal(t, "com.google.guava/guava", mod.Name)

	// 验证外部符号节点
	node := g.GetNode(javaID)
	require.NotNil(t, node)
	require.NotNil(t, node.Meta)
	assert.Equal(t, true, node.Meta["is_external"])
}

func TestEnsureExternalNode_PythonClassNameHasFunctionKind(t *testing.T) {
	// Python 类名（如 flask.Flask.）不含 "()."，因此 kindForExternalSymbol
	// 会走退路返回 KindFunction。这是当前已知的合理限制。
	g := graph_memory.New()

	nodeID := ensureExternalNode(g, "scip-python pypi flask 2.3.0 flask.Flask.", "python", "scip-python")
	pyFlaskExpected := basetypes.ToNode{NodeKind: basetypes.KindFunction, Name: "Flask", PkgName: "flask", Language: "python", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	assert.Equal(t, pyFlaskExpected, nodeID)

	node := g.GetNode(nodeID)
	require.NotNil(t, node)
	// 退路为 KindFunction，因 SCIP 不区分 type/function
	assert.Equal(t, basetypes.KindFunction, node.Kind)
}

func TestEnsureExternalNode_CSharpFieldHasTypeKind(t *testing.T) {
	// C# 属性/字段含 "#" 符号，应推断为 KindType
	g := graph_memory.New()

	nodeID := ensureExternalNode(g, "scip-dotnet nuget Newtonsoft.Json 13.0.0 Newtonsoft.Json.JsonSerializer#Settings.", "csharp", "scip-dotnet")
	csharpExpected := basetypes.ToNode{NodeKind: basetypes.KindType, Name: "Settings", PkgName: "Newtonsoft.Json", Language: "csharp", Source: basetypes.SourceImport, IsResolved: true}.ToNodeID()
	assert.Equal(t, csharpExpected, nodeID)

	node := g.GetNode(nodeID)
	require.NotNil(t, node)
	assert.Equal(t, basetypes.KindType, node.Kind)
}
