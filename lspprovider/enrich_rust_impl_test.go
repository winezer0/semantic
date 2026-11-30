package lspprovider

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// TestRustImplementationOccurrence rejects nearby declarations and ambiguous AST facts.
func TestRustImplementationOccurrence(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		trait     string
		line      int
		ambiguous bool
		external  bool
		want      bool
	}{
		{"impl block", "Runner", 8, false, false, true},
		{"other trait", "Other", 8, false, false, false},
		{"other implementation", "Runner", 20, false, false, false},
		{"ambiguous", "Runner", 8, true, false, false},
		{"external trait", "Runner", 8, false, true, true},
		{"external type", "Runner", 8, false, false, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			root := t.TempDir()
			trait := &basetypes.Node{Kind: basetypes.KindInterface, Name: "Runner", FilePath: "trait.rs", Language: basetypes.LanguageRust, StartLine: 1}
			if scenario.external {
				trait.FilePath = ""
			}
			trait.ID = lspTestNodeID(trait.Kind, trait.Name, trait.FilePath, trait.Language)
			typ := &basetypes.Node{Kind: basetypes.KindType, Name: "Concrete", FilePath: "impl.rs", Language: basetypes.LanguageRust, StartLine: 4, EndLine: 6}
			if scenario.name == "external type" {
				typ.FilePath = ""
			}
			typ.ID = lspTestNodeID(typ.Kind, typ.Name, typ.FilePath, typ.Language)
			stub := basetypes.ToNode{Name: scenario.trait, NodeKind: basetypes.KindInterface, Language: basetypes.LanguageRust}.ToNodeID()
			edge := &basetypes.Edge{From: typ.ID, To: stub, Kind: basetypes.EdgeImplements, SourceFile: "impl.rs", Line: scenario.line, Origin: basetypes.OriginASTInferred}
			edges := []*basetypes.Edge{edge}
			if scenario.ambiguous {
				duplicate := *edge
				duplicate.SourceCol = 2
				edges = append(edges, &duplicate)
			}
			g := memstore.NewMemoryStore([]*basetypes.Node{trait, typ}, edges)
			locator, err := newNodeLocator(t.Context(), g, nil)
			require.NoError(t, err)
			locationNode := *typ
			locationNode.FilePath = "impl.rs"
			locationNode.StartLine = 8
			p := NewProvider("rust-analyzer", nil, []string{basetypes.LanguageRust}, 1, nil)
			result := &semtypes.EnrichResult{}
			require.NoError(t, p.applyImplementationLocations(t.Context(), g, root, locator, trait, []lspclient.Location{nodeLocation(root, &locationNode)}, result))
			got, err := g.AllEdgesContext(t.Context())
			require.NoError(t, err)
			require.Len(t, got, len(edges))
			if scenario.want {
				require.Equal(t, trait.ID, got[0].To)
				require.Equal(t, typ.ID, got[0].From)
				require.Equal(t, basetypes.OriginLSPResolved, got[0].Origin)
				require.Equal(t, 8, got[0].Line)
				require.Equal(t, 1, result.EdgesConfirmed)
				require.NoError(t, p.applyImplementationLocations(t.Context(), g, root, locator, trait, []lspclient.Location{nodeLocation(root, &locationNode)}, result))
				require.Equal(t, 1, result.EdgesConfirmed)
			} else {
				require.Equal(t, stub, got[0].To)
				require.Zero(t, result.EdgesConfirmed)
			}
		})
	}
}
