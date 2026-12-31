package scip

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/testgraph"
)

// TestProviderConfigurationContract covers metadata and enabled configuration boundaries.
func TestProviderConfigurationContract(t *testing.T) {
	for _, cfg := range DefaultConfigs() {
		p := NewProviderFromConfig(&cfg, 0, nil)
		if !cfg.Enabled {
			require.Nil(t, p)
			continue
		}
		require.Equal(t, cfg.Languages, p.Languages())
		require.Equal(t, "scip-"+cfg.Languages[0], p.Name())
		require.NoError(t, p.Close())
		require.Equal(t, cfg.HealthCheck, p.healthCheck)
	}
	require.Nil(t, NewProviderFromConfig(&semtypes.SCIPProviderConfig{ProviderConfigEntry: semtypes.ProviderConfigEntry{Enabled: true}}, 0, nil))
	p := NewProvider("missing-scip-executable", nil, []string{"go"}, 1, nil)
	require.False(t, p.Available())
	require.ErrorContains(t, p.HealthCheck(""), "not found")
	result, err := p.EnrichFile(t.Context(), nil, "", "")
	require.NoError(t, err)
	require.Nil(t, result)
}

// TestFallbackImplementationContract confirms compatible methods and idempotent graph evidence.
func TestFallbackImplementationContract(t *testing.T) {
	g := memstore.New()
	p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	interfaceID := scipTestNodeID(basetypes.KindInterface, "Reader", "main.go")
	typeID := scipTestNodeID(basetypes.KindType, "File", "main.go")
	for _, node := range []*basetypes.Node{
		{ID: interfaceID, Kind: basetypes.KindInterface, Name: "Reader", Meta: map[string]any{basetypes.MetaMethods: []any{"Read", 42}}},
		{ID: typeID, Kind: basetypes.KindType, Name: "File", Meta: map[string]any{basetypes.MetaMethods: []any{"Read", 42}}},
	} {
		require.NoError(t, g.AddNodeContext(t.Context(), node))
	}
	result := &semtypes.EnrichResult{}
	require.NoError(t, p.detectImplementsFallback(t.Context(), g, result))
	require.Equal(t, 1, result.EdgesAdded)
	edges := testgraph.OutEdges(t.Context(), g, typeID)
	require.Len(t, edges, 1)
	require.Equal(t, interfaceID, edges[0].To)
	require.Equal(t, basetypes.EdgeImplements, edges[0].Kind)
	require.NoError(t, p.detectImplementsFallback(t.Context(), g, result))
	require.Equal(t, 1, result.EdgesAdded)
	require.False(t, implementsAll([]string{"Read"}, []string{"Read", "Close"}))
	require.False(t, implementsAll([]string{"Write"}, []string{"Read"}))
	require.Equal(t, []string{"Read"}, extractInterfaceMethods(&basetypes.Node{Meta: map[string]any{basetypes.MetaMethods: []any{"Read"}}}))
	require.Nil(t, extractInterfaceMethods(&basetypes.Node{}))
}

// TestDefinitionAndWorkspaceBoundaries prevents symbol-kind and workspace path confusion.
func TestDefinitionAndWorkspaceBoundaries(t *testing.T) {
	for _, test := range []struct {
		node *basetypes.Node
		want basetypes.EdgeKind
	}{
		{nil, ""}, {&basetypes.Node{Kind: basetypes.KindVariable}, basetypes.EdgeReads}, {&basetypes.Node{Kind: basetypes.KindFile}, basetypes.EdgeReferences},
	} {
		require.Equal(t, test.want, inferEdgeKind(nil, test.node))
	}
	for _, test := range []struct {
		symbol string
		want   []basetypes.NodeKind
	}{
		{" ", nil}, {"Foo().", []basetypes.NodeKind{basetypes.KindFunction, basetypes.KindMethod}},
		{"Type.Run().", []basetypes.NodeKind{basetypes.KindMethod, basetypes.KindFunction}},
		{"Type#", []basetypes.NodeKind{basetypes.KindType, basetypes.KindInterface, basetypes.KindVariable, basetypes.KindConstant, basetypes.KindField}},
	} {
		require.Equal(t, test.want, expectedDefinitionKinds(test.symbol))
	}
	g := memstore.New()
	node := &basetypes.Node{ID: scipTestNodeID(basetypes.KindFunction, "Run", "main.go"), Kind: basetypes.KindFunction, Name: "Run", FilePath: "main.go"}
	require.NoError(t, g.AddNodeContext(t.Context(), node))
	for _, test := range []struct {
		name  string
		kinds []basetypes.NodeKind
		want  *basetypes.Node
	}{
		{"Run", []basetypes.NodeKind{basetypes.KindType}, nil}, {"Absent", nil, nil}, {"Run", []basetypes.NodeKind{basetypes.KindFunction}, node},
	} {
		found, err := matchNodeByNameAndKinds(t.Context(), g, test.name, "main.go", test.kinds)
		require.NoError(t, err)
		require.Equal(t, test.want, found)
	}
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module fixture"), 0600))
	require.Equal(t, "nested/", computeSCIPPathPrefix(filepath.Join(root, "nested")))
	require.Equal(t, "main.go", normalizeSCIPPath("nested/main.go", "nested/"))
	require.NotEmpty(t, externalModuleTarget("go", basetypes.ModulePathStdlib).ToNodeID())
}
