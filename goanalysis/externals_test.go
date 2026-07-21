package goanalysis

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/codeindex/graph/graph_memory"
	"github.com/winezer0/parser/basetypes"
)

// 外部符号 ID 生成器 — 统一使用 ToNode.EncodeToNode() 生成，避免硬编码格式字符串
var (
	fmtPrintlnID = basetypes.ToNode{
		NodeKind: basetypes.KindFunction, Name: "Println", PkgName: "fmt",
		Language: "go", IsResolved: true,
	}.ToNodeID()

	fmtStringerID = basetypes.ToNode{
		NodeKind: basetypes.KindInterface, Name: "Stringer", PkgName: "fmt",
		Language: "go", IsResolved: true,
	}.ToNodeID()

	osFileWriteID = basetypes.ToNode{
		NodeKind: basetypes.KindMethod, TypeName: "File", Method: "Write", PkgName: "os",
		Language: "go", IsResolved: true,
	}.ToNodeID()
)

// externalNodeIDByToNode 根据符号信息生成统一格式外部符号 ID
func externalNodeIDByToNode(kind basetypes.NodeKind, name, pkg, typeName string) string {
	return basetypes.ToNode{
		NodeKind: kind, Name: name, PkgName: pkg, TypeName: typeName,
		Language: "go", IsResolved: true,
	}.ToNodeID()
}

// hasExternalPrefix 判断节点 ID 是否为外部符号（统一格式兼容）
func hasExternalPrefix(id string) bool {
	tn := basetypes.ParseUnifiedNodeID(id)
	return tn.PkgName != "" && tn.FilePath == ""
}

// stdlibCallerFixture 写入一个调用 fmt.Println（标准库顶层函数）并使用
// fmt.Stringer（标准库接口）的单包模块。用于驱动 externals attribution 测试。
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
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: "main.go::Greet", Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner", Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner.String", Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)

	// fmt.Println 应落地为统一格式外部函数节点
	println := g.GetNode(fmtPrintlnID)
	require.NotNil(t, println, "expected synthetic node for fmt.Println")
	assert.Equal(t, basetypes.KindFunction, println.Kind)
	assert.Equal(t, "Println", println.Name)
	assert.Equal(t, "go", println.Language)
	require.NotNil(t, println.Meta)
	assert.Equal(t, basetypes.SourceStd, println.Source)
	assert.NotContains(t, println.Meta, basetypes.MetaIsExternal)
	assert.Equal(t, "stdlib", println.Meta[basetypes.MetaModuleKind])
	assert.Equal(t, "fmt", println.Meta[basetypes.MetaImportPath])
	assert.Equal(t, "go-types", println.Meta[basetypes.MetaSemanticSource])
	sig, _ := println.Meta[basetypes.MetaSignature].(string)
	assert.Contains(t, sig, "Println")

	// 标准库模块节点仅物化一次。
	stdlib := g.GetNode(stdlibModuleID)
	require.NotNil(t, stdlib, "expected synthetic stdlib module node")
	assert.Equal(t, basetypes.KindModule, stdlib.Kind)
	assert.Equal(t, "stdlib", stdlib.Meta[basetypes.MetaModuleKind])

	// Greet → fmt.Println 通过 EdgeCalls 以 lsp_resolved 连接。
	var callEdge *basetypes.Edge
	for _, e := range g.GetOutEdges("main.go::Greet") {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			callEdge = e
			break
		}
	}

	require.NotNil(t, callEdge, "expected EdgeCalls Greet → fmt.Println")
	assert.Equal(t, basetypes.OriginLSPResolved, callEdge.Origin)
	assert.Equal(t, "go-types", callEdge.Meta[basetypes.MetaSemanticSource])

	// 外部符号 → 模块，通过 EdgeDependsOnModule 连接。
	var modEdge *basetypes.Edge
	for _, e := range g.GetOutEdges(fmtPrintlnID) {
		if e.To == stdlibModuleID && e.Kind == basetypes.EdgeDependsOnModule {
			modEdge = e
			break
		}
	}
	require.NotNil(t, modEdge, "external symbol must link to its module via EdgeDependsOnModule")
	assert.Equal(t, basetypes.OriginLSPResolved, modEdge.Origin)

	// fmt.Stringer 应落地为 KindInterface 类型的外部节点。
	stringer := g.GetNode(fmtStringerID)
	require.NotNil(t, stringer, "expected synthetic node for fmt.Stringer")
	assert.Equal(t, basetypes.KindInterface, stringer.Kind)
}

func TestExternals_DepInModuleCacheGetsModuleNode(t *testing.T) {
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
		ID: "main.go::Use", Kind: basetypes.KindFunction, Name: "Use",
		FilePath: "main.go", StartLine: 5, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	res, err := p.Enrich(g, root)
	require.NoError(t, err)
	require.NotNil(t, res)

	expectedModuleID := basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName("golang.org/x/tools"),
		PkgName:    "golang.org/x/tools",
		Language:   "go",
		Version:    "v0.20.0",
		IsResolved: true,
	}.ToNodeID()
	var foundModule *basetypes.Node
	for _, n := range g.AllNodes() {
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
	for _, e := range g.GetOutEdges("main.go::Use") {
		tn := basetypes.ParseUnifiedNodeID(e.To)
		if tn.PkgName == "golang.org/x/tools/go/packages" {
			edge = e
			break
		}
	}
	require.NotNil(t, edge, "expected an edge from Use to a packages.* external node")
	assert.Equal(t, basetypes.OriginLSPResolved, edge.Origin)
}

func TestExternals_ClaimsResolverStubEdge(t *testing.T) {
	t.Parallel()
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: "main.go::Greet", Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner", Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner.String", Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	stubEdge := &basetypes.Edge{
		From: "main.go::Greet", To: basetypes.ToNode{NodeKind: basetypes.KindFunction, Language: "go", Name: "Println", PkgName: "fmt", IsResolved: true}.ToNodeID(), Kind: basetypes.EdgeCalls,
		Source:     basetypes.SourceStd,
		SourceFile: "main.go", Line: 10,
		Confidence: 0.0, ConfidenceLabel: "INFERRED",
		Origin: basetypes.OriginTextMatched,
	}
	g.AddEdge(stubEdge)

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)

	// 原始 stub 边经 enrichment 升级后仍指向同一节点，
	// 验证边的 Origin/Confidence 已升级即可。

	var realEdge *basetypes.Edge
	for _, e := range g.GetOutEdges("main.go::Greet") {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			realEdge = e
			break
		}
	}
	require.NotNil(t, realEdge)
	assert.Equal(t, basetypes.OriginLSPResolved, realEdge.Origin, "claimed stub edges must be promoted to lsp_resolved")
	assert.Equal(t, 1.0, realEdge.Confidence)
	require.NotNil(t, realEdge.Meta)
	assert.Equal(t, "go-types", realEdge.Meta[basetypes.MetaSemanticSource])

	// stub edge 的同一指针必须指向真实节点。
	assert.Same(t, stubEdge, realEdge, "canonical stub edge should still be upgraded in place")
}

func TestExternals_ClaimsFuzzyStubByLineAndName(t *testing.T) {
	t.Parallel()
	// 解析器对无法分类的外部接收者方法调用（如 os.Stdout.Write）
	// 会发出 UNRS::*.Method 格式的存根。模糊认领路径通过
	// (行号, 尾部名称) 匹配，确保存根不会与真实外部节点共存。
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
		ID: "main.go::Write", Kind: basetypes.KindFunction, Name: "Write",
		FilePath: "main.go", StartLine: 5, EndLine: 7, Language: "go",
	})
	stubEdge := &basetypes.Edge{
		From: "main.go::Write", To: "UNRS::*.Write", Kind: basetypes.EdgeCalls,
		SourceFile: "main.go", Line: 6,
		Confidence: 0.0, ConfidenceLabel: "INFERRED",
		Origin: basetypes.OriginTextMatched,
	}
	g.AddEdge(stubEdge)

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)

	// stub bucket 必须清空——模糊认领应已重写该边。
	stubInBucket := false
	for _, e := range g.GetInEdges("UNRS::*.Write") {
		_ = e
		stubInBucket = true
	}
	assert.True(t, stubInBucket, "legacy unresolved target must remain unclaimed")

	// 真实外部方法节点应持有该调用。
	realNode := g.GetNode(osFileWriteID)
	require.NotNil(t, realNode, "expected os.File.Write external node to be created")
	assert.Equal(t, basetypes.KindMethod, realNode.Kind)
	assert.Equal(t, "File", realNode.Meta[basetypes.MetaReceiver])

	var realEdge *basetypes.Edge
	for _, e := range g.GetOutEdges("main.go::Write") {
		if e.To == osFileWriteID && e.Kind == basetypes.EdgeCalls {
			realEdge = e
			break
		}
	}
	require.NotNil(t, realEdge, "expected EdgeCalls Write → os.File.Write")
	assert.Equal(t, basetypes.OriginLSPResolved, realEdge.Origin)
	assert.NotSame(t, stubEdge, realEdge, "legacy stub edge must not be reused")
}

func TestExternals_FuzzyClaimDoesNotMatchAcrossLines(t *testing.T) {
	t.Parallel()
	// 保守性检查：如果 stub 边在不同行，模糊认领必须不匹配——
	// 否则会破坏同名但无关的出边。
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: "main.go::Greet", Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner", Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner.String", Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})
	wrongLineStub := &basetypes.Edge{
		From: "main.go::Greet", To: "UNRS::*.Println", Kind: basetypes.EdgeCalls,
		SourceFile: "main.go", Line: 99,
	}
	g.AddEdge(wrongLineStub)

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)

	stillThere := false
	for _, e := range g.GetInEdges("UNRS::*.Println") {
		_ = e
		stillThere = true
	}
	assert.True(t, stillThere, "legacy unresolved target must remain unclaimed across lines")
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
			}.ToNodeID(),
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
			target: basetypes.ToNode{NodeKind: basetypes.KindMethod, Language: basetypes.LanguageGo, Name: "Write", PkgName: "os", TypeName: "File", IsResolved: true}.ToNodeID(),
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
		name   string
		target string
		source string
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
			}.ToNodeID(),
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
			name:   "dep source remains accepted",
			target: "UNRS::*.Write",
			source: basetypes.SourceDep,
			want:   true,
		},
		{
			name:   "stdlib source remains accepted",
			target: "UNRS::*.Write",
			source: basetypes.SourceStd,
			want:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isStubTarget(tt.target, tt.source))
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
			}.ToNodeID(),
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
			target: basetypes.ToNode{NodeKind: basetypes.KindMethod, Language: basetypes.LanguageGo, Name: "Read", PkgName: "os", TypeName: "File", IsResolved: false}.ToNodeID(),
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
		ID: "main.go::Loop", Kind: basetypes.KindFunction, Name: "Loop",
		FilePath: "main.go", StartLine: 3, EndLine: 9, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)

	for _, n := range g.AllNodes() {
		if n.Kind == basetypes.KindModule {
			continue
		}
		if !hasExternalPrefix(n.ID) {
			continue
		}
		t.Fatalf("unexpected external node from universe-scope obj: %s", n.ID)
	}
}

func TestExternals_IdempotentOnReEnrich(t *testing.T) {
	t.Parallel()
	root := resolvedTempDir(t)
	stdlibCallerFixture(t, root)

	g := graph_memory.New()
	g.AddNode(&basetypes.Node{
		ID: "main.go::Greet", Kind: basetypes.KindFunction, Name: "Greet",
		FilePath: "main.go", StartLine: 9, EndLine: 12, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner", Kind: basetypes.KindType, Name: "Banner",
		FilePath: "main.go", StartLine: 5, EndLine: 5, Language: "go",
	})
	g.AddNode(&basetypes.Node{
		ID: "main.go::Banner.String", Kind: basetypes.KindMethod, Name: "String",
		FilePath: "main.go", StartLine: 7, EndLine: 7, Language: "go",
	})

	p := newTestProvider(t)
	_, err := p.Enrich(g, root)
	require.NoError(t, err)
	_, err = p.Enrich(g, root)
	require.NoError(t, err)

	// 统计 Greet → fmt.Println 边。重复 Enrich 不得产生重复。
	matchingEdges := 0
	for _, e := range g.GetOutEdges("main.go::Greet") {
		if e.To == fmtPrintlnID && e.Kind == basetypes.EdgeCalls {
			matchingEdges++
		}
	}
	assert.Equal(t, 1, matchingEdges, "re-enrichment must not duplicate the external call edge")

	// 标准库模块节点仅一个。
	count := 0
	for _, n := range g.AllNodes() {
		if n.ID == stdlibModuleID {
			count++
		}
	}
	assert.Equal(t, 1, count)
}
