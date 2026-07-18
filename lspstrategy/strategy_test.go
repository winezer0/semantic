package lspstrategy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/enrich"
)

// --- Registry ---

func TestResolve_ReturnsDefaultWhenNoSpecificStrategy(t *testing.T) {
	t.Parallel()
	s := Resolve("gopls", "go")
	require.NotNil(t, s)
	assert.Equal(t, "default", s.Name())
}

func TestResolve_ProviderExactMatch(t *testing.T) {
	t.Parallel()
	custom := &mockStrategy{name: "clangd-cpp", provider: "clangd", language: "cpp"}
	Register(custom)
	defer clearRegistry()

	s := Resolve("clangd", "cpp")
	require.NotNil(t, s)
	assert.Equal(t, "clangd-cpp", s.Name())
}

func TestResolve_PriorityProviderExactOverDefault(t *testing.T) {
	t.Parallel()
	Register(&mockStrategy{name: "clangd-cpp", provider: "clangd", language: "cpp"})
	defer clearRegistry()

	s := Resolve("clangd", "cpp")
	require.NotNil(t, s)
	assert.Equal(t, "clangd-cpp", s.Name())
}

func TestResolve_ProviderDefaultFallback(t *testing.T) {
	t.Parallel()
	lang := &mockStrategy{name: "lang-go", provider: "", language: "go"}
	Register(lang)
	defer clearRegistry()

	s := Resolve("gopls", "go")
	require.NotNil(t, s)
	assert.Equal(t, "lang-go", s.Name(), "language match should beat global default")
}

func TestResolve_ReturnsNilWhenNoMatch(t *testing.T) {
	t.Parallel()
	clearRegistry()
	s := Resolve("gopls", "go")
	assert.Nil(t, s)
}

func TestRegister(t *testing.T) {
	t.Parallel()
	clearRegistry()
	Register(&DefaultStrategy{})
	assert.NotNil(t, Resolve("", ""))
}

// --- DefaultStrategy ---

func TestDefaultStrategy_Name(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "default", (&DefaultStrategy{}).Name())
}

func TestDefaultStrategy_Match(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	assert.True(t, s.Match("", ""))
	assert.False(t, s.Match("gopls", ""))
	assert.False(t, s.Match("", "go"))
	assert.False(t, s.Match("gopls", "go"))
}

func TestDefaultStrategy_ClassifyReference_Import(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyReference(ReferenceContext{
		TargetNode: &basetypes.Node{Kind: basetypes.KindImport},
	})
	assert.Equal(t, basetypes.EdgeKind(""), kind, "import should be skipped")
}

func TestDefaultStrategy_ClassifyReference_Local(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyReference(ReferenceContext{
		TargetNode: &basetypes.Node{Kind: basetypes.KindLocal},
	})
	assert.Equal(t, basetypes.EdgeReads, kind)
}

func TestDefaultStrategy_ClassifyReference_MemberOf(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyReference(ReferenceContext{
		FromNode:   &basetypes.Node{Kind: basetypes.KindMethod, ID: "pkg.Type.Method"},
		TargetNode: &basetypes.Node{Kind: basetypes.KindType, ID: "pkg.Type"},
	})
	assert.Equal(t, basetypes.EdgeMemberOf, kind)
}

func TestDefaultStrategy_ClassifyReference_GenericRef(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyReference(ReferenceContext{
		FromNode:   &basetypes.Node{Kind: basetypes.KindFunction},
		TargetNode: &basetypes.Node{Kind: basetypes.KindFunction, ID: "pkg.Foo"},
	})
	assert.Equal(t, basetypes.EdgeReferences, kind)
}

func TestDefaultStrategy_ClassifyReference_NilTarget(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyReference(ReferenceContext{TargetNode: nil})
	assert.Equal(t, basetypes.EdgeKind(""), kind)
}

func TestDefaultStrategy_BuildClaimSpec(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	spec := s.BuildClaimSpec(ClaimContext{
		FromNode: &basetypes.Node{ID: "a.go::Foo"},
		ToNode:   &basetypes.Node{ID: "b.go::Bar", Kind: basetypes.KindFunction},
		Kind:     basetypes.EdgeCalls,
		Line:     42,
	})
	assert.Equal(t, "a.go::Foo", spec.FromID)
	assert.Equal(t, basetypes.EdgeCalls, spec.Kind)
	assert.Equal(t, "b.go::Bar", spec.NewTargetID)
	assert.Equal(t, 42, spec.Line)
	assert.Equal(t, []basetypes.NodeKind{basetypes.KindFunction}, spec.ExpectedKinds)
}

func TestDefaultStrategy_BuildClaimSpec_NilToNode(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	spec := s.BuildClaimSpec(ClaimContext{
		FromNode: &basetypes.Node{ID: "a.go::Foo"},
		ToNode:   nil,
		Kind:     basetypes.EdgeCalls,
	})
	assert.Empty(t, spec.NewTargetID)
	assert.Empty(t, spec.ExpectedKinds)
}

func TestDefaultStrategy_ShouldPromoteReference(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	assert.False(t, s.ShouldPromoteReference(ReferenceContext{}))
}

func TestDefaultStrategy_ClassifyTypeRelation_Impl(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyTypeRelation(TypeRelationContext{
		FromNode: &basetypes.Node{Kind: basetypes.KindType, ID: "pkg.Concrete"},
		ToNode:   &basetypes.Node{Kind: basetypes.KindInterface, ID: "pkg.Ifacer"},
	})
	assert.Equal(t, basetypes.EdgeImplements, kind)
}

func TestDefaultStrategy_ClassifyTypeRelation_Extends(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyTypeRelation(TypeRelationContext{
		FromNode: &basetypes.Node{Kind: basetypes.KindType, ID: "pkg.Child"},
		ToNode:   &basetypes.Node{Kind: basetypes.KindType, ID: "pkg.Parent"},
	})
	assert.Equal(t, basetypes.EdgeExtends, kind)
}

func TestDefaultStrategy_ClassifyTypeRelation_InterfaceToInterface(t *testing.T) {
	t.Parallel()
	s := &DefaultStrategy{}
	kind := s.ClassifyTypeRelation(TypeRelationContext{
		FromNode: &basetypes.Node{Kind: basetypes.KindInterface, ID: "pkg.ChildIface"},
		ToNode:   &basetypes.Node{Kind: basetypes.KindInterface, ID: "pkg.ParentIface"},
	})
	assert.Equal(t, basetypes.EdgeExtends, kind, "interface-to-interface should be extends, not implements")
}

// --- helpers ---

type mockStrategy struct {
	name     string
	provider string
	language string
}

func (m *mockStrategy) Name() string { return m.name }
func (m *mockStrategy) Match(provider, language string) bool {
	return provider == m.provider && language == m.language
}
func (m *mockStrategy) ClassifyReference(ctx ReferenceContext) basetypes.EdgeKind {
	return basetypes.EdgeReferences
}
func (m *mockStrategy) ClassifyTypeRelation(ctx TypeRelationContext) basetypes.EdgeKind {
	return basetypes.EdgeExtends
}
func (m *mockStrategy) BuildClaimSpec(ctx ClaimContext) enrich.ClaimSpec {
	return enrich.ClaimSpec{FromID: ctx.FromNode.ID, Kind: ctx.Kind, NewTargetID: ctx.ToNode.ID}
}
func (m *mockStrategy) ShouldPromoteReference(ctx ReferenceContext) bool {
	return false
}

func clearRegistry() {
	strategies = nil
}
