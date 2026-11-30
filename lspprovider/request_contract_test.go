package lspprovider

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// TestRequestContracts verifies public requests preserve server errors and parsed responses.
func TestRequestContracts(t *testing.T) {
	root, _, nodes := providerGraph(t)
	location := nodeLocation(root, nodes[1])
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "responses", true: "server errors"}[failure], func(t *testing.T) {
			server := newFakeLSPServer()
			responses := map[string]any{
				"textDocument/definition":           []lspclient.Location{location},
				"textDocument/references":           []lspclient.Location{location},
				"textDocument/implementation":       []lspclient.Location{location},
				"textDocument/hover":                lspclient.HoverResult{},
				"textDocument/codeAction":           []lspclient.CodeActionOrCommand{},
				"workspace/applyEdit":               lspclient.ApplyWorkspaceEditResponse{Applied: true},
				"workspace/executeCommand":          nil,
				"textDocument/prepareCallHierarchy": []lspclient.CallHierarchyItem{{Name: "Target"}},
				"textDocument/prepareTypeHierarchy": []lspclient.TypeHierarchyItem{{Name: "Concrete"}},
				"callHierarchy/incomingCalls":       []lspclient.CallHierarchyIncomingCall{},
				"callHierarchy/outgoingCalls":       []lspclient.CallHierarchyOutgoingCall{},
				"typeHierarchy/supertypes":          []lspclient.TypeHierarchyItem{{Name: "Contract"}},
				"typeHierarchy/subtypes":            []lspclient.TypeHierarchyItem{{Name: "Concrete"}},
			}
			for method, response := range responses {
				server.handle(method, func(json.RawMessage) (any, *lspclient.JSONRPCError) {
					if failure {
						return nil, &lspclient.JSONRPCError{Code: -32001, Message: "fixture request rejected"}
					}
					return response, nil
				})
			}
			p, cleanup := providerWithFakeServer(t, server, []string{"go"})
			defer cleanup()
			checks := []func() error{
				func() error {
					v, e := p.Definition(root, "sample.go", 5, 2)
					if !failure {
						require.Equal(t, []lspclient.Location{location}, v)
					}
					return e
				},
				func() error {
					v, e := p.FindReferences(root, "sample.go", 5, 2, false)
					if !failure {
						require.Equal(t, []lspclient.Location{location}, v)
					}
					return e
				},
				func() error {
					v, e := p.FindImplementations(root, "sample.go", 13, 1)
					if !failure {
						require.Equal(t, []lspclient.Location{location}, v)
					}
					return e
				},
				func() error { _, e := p.Hover(root, "sample.go", 5, 2); return e },
				func() error { _, e := p.CodeActions(root, "sample.go", lspclient.Range{}, nil, nil); return e },
				func() error {
					v, e := p.ApplyWorkspaceEdit(root, lspclient.WorkspaceEdit{}, "fixture")
					if !failure {
						require.True(t, v.Applied)
					}
					return e
				},
				func() error { return p.ExecuteCommand(root, "fixture", nil) },
				func() error {
					v, e := p.PrepareCallHierarchy(root, "sample.go", 5, 2)
					if !failure {
						require.Equal(t, "Target", v[0].Name)
					}
					return e
				},
				func() error {
					v, e := p.PrepareTypeHierarchy(root, "sample.go", 16, 1)
					if !failure {
						require.Equal(t, "Concrete", v[0].Name)
					}
					return e
				},
				func() error { _, e := p.IncomingCalls(root, lspclient.CallHierarchyItem{}); return e },
				func() error { _, e := p.OutgoingCalls(root, lspclient.CallHierarchyItem{}); return e },
				func() error {
					v, e := p.Supertypes(root, lspclient.TypeHierarchyItem{})
					if !failure {
						require.Equal(t, "Contract", v[0].Name)
					}
					return e
				},
				func() error {
					v, e := p.Subtypes(root, lspclient.TypeHierarchyItem{})
					if !failure {
						require.Equal(t, "Concrete", v[0].Name)
					}
					return e
				},
			}
			for _, check := range checks {
				err := check()
				if failure {
					require.EqualError(t, err, "LSP error -32001: fixture request rejected")
				} else {
					require.NoError(t, err)
				}
			}
		})
	}
}

// TestDefinitionResultForms verifies null, singleton and invalid response forms.
func TestDefinitionResultForms(t *testing.T) {
	root, _, nodes := providerGraph(t)
	for _, response := range []any{nil, nodeLocation(root, nodes[1]), "invalid"} {
		server := newFakeLSPServer()
		server.handle("textDocument/definition", func(json.RawMessage) (any, *lspclient.JSONRPCError) { return response, nil })
		p, cleanup := providerWithFakeServer(t, server, []string{"go"})
		value, err := p.Definition(root, "sample.go", 5, 2)
		if response == "invalid" {
			require.EqualError(t, err, "unexpected definition result type")
		} else {
			require.NoError(t, err)
			if response == nil {
				require.Nil(t, value)
			} else {
				require.Equal(t, []lspclient.Location{nodeLocation(root, nodes[1])}, value)
			}
		}
		cleanup()
	}
}

// TestProviderMetadataAndBoundaries covers public configuration and filesystem failure contracts.
func TestProviderMetadataAndBoundaries(t *testing.T) {
	require.Nil(t, NewProviderFromConfig(nil, nil))
	require.Nil(t, NewProviderFromConfig(&semtypes.LSPProviderConfig{}, nil))
	var absent *Provider
	require.Equal(t, "lsp", absent.Name())
	p := NewProvider("missing-fixture-command", nil, []string{"go"}, 0, nil)
	require.False(t, p.Available())
	require.Error(t, p.HealthCheck(t.TempDir()))
	require.Equal(t, []string{"go"}, p.Languages())
	require.Nil(t, p.Client())
	require.NoError(t, p.Close())
	require.Equal(t, int64(0), p.ReconnectAttempts())
	p.SetWorkspaceFolders([]string{"additional"})
	require.Equal(t, []string{"additional"}, p.workspaceFolders)
	require.NotNil(t, p.HealthIdentity())
	root, g, _ := providerGraph(t)
	server := newFakeLSPServer()
	connected, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	require.NoError(t, connected.EnsureFileOpen(root, "sample.go"))
	require.NotEmpty(t, connected.GetSource(root, "sample.go"))
	result, err := connected.EnrichFile(t.Context(), g, root, "sample.go")
	require.NoError(t, err)
	require.Equal(t, "go", result.Language)
	require.Error(t, connected.EnsureFileOpen(root, "absent.go"))
	_, err = connected.AcquireDoc(root, "absent.go")
	require.Error(t, err)
	require.NoError(t, connected.ReleaseDoc(nil))
	require.NoError(t, connected.PushSimulatedContent(filepath.Join(root, "sample.go"), "package sample"))
	require.Equal(t, []byte("package sample"), connected.GetSource(root, "sample.go"))
	require.ErrorIs(t, p.EnsureClient(root), errProviderClosed)
	p = NewProvider("fixture", nil, []string{"go"}, 1, nil)
	p.connectOnce = func(string) error { return errors.New("connection rejected") }
	require.EqualError(t, p.request(root, "fixture", nil, nil), "connection rejected")
	_, err = p.EnrichFile(t.Context(), g, root, "sample.go")
	require.EqualError(t, err, "connection rejected")
}
