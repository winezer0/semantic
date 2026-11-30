package semmgr

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/tsmgr"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/lspuri"
	"github.com/winezer0/semantic/semtypes"
)

type countedRealProvider struct {
	*lspprovider.Provider
	checks atomic.Int64
}

// HealthCheck counts real protocol probes while retaining the production implementation.
func (p *countedRealProvider) HealthCheck(root string) error {
	p.checks.Add(1)
	return p.Provider.HealthCheck(root)
}

// TestRealProjectLifecycle exercises actual language parsers and LSPs against shared projects.
func TestRealProjectLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real multi-language project and installed LSP integration in short mode")
	}
	// Copied fixture modules must not inherit the development workspace in language-server subprocesses.
	t.Setenv("GOWORK", "off")
	servers := []struct {
		language, fixture, file, symbol, binary string
		args                                    []string
	}{
		{"go", "go", "main.go", "execHandler", "gopls", nil},
		{"csharp", "cs", "Program.cs", "Program", "omnisharp", []string{"-lsp", "--no-msbuild"}},
		{"python", "python", "func_call.py", "FuncCall", "pyright-langserver", []string{"--stdio"}},
	}
	for selected, server := range servers {
		t.Run(server.language, func(t *testing.T) {
			if _, err := exec.LookPath(server.binary); err != nil {
				if os.Getenv("SEMANTIC_REQUIRE_REAL_LSP") == "1" {
					t.Fatal(err)
				}
				t.Skipf("real language server unavailable: %v", err)
			}
			root := t.TempDir()
			if err := os.CopyFS(root, os.DirFS(filepath.Join("../../vulndemo/easy", server.fixture))); err != nil {
				t.Fatal(err)
			}
			registry := tsmgr.NewRegistry()
			registry.RegisterAll()
			defer registry.Close()
			extractor, ok := registry.GetByLanguage(server.language)
			if !ok {
				t.Fatalf("missing actual parser for %s", server.language)
			}
			source, err := os.ReadFile(filepath.Join(root, server.file))
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := extractor.Extract(server.file, source, &basetypes.ParserContext{
				Workspace: &basetypes.WorkspaceContext{Root: root, RepoPrefix: "real"},
			})
			if err != nil {
				t.Fatal(err)
			}
			if parsed.Tree != nil {
				defer parsed.Tree.Close()
			}
			graph := memstore.NewMemoryStore(parsed.Nodes, parsed.Edges)
			manager := NewManager(semtypes.Config{Enabled: true}, nil)
			providers := make([]*countedRealProvider, len(servers))
			for i, config := range servers {
				providers[i] = &countedRealProvider{Provider: lspprovider.NewProviderFromConfig(&semtypes.LSPProviderConfig{
					ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "real-" + config.language, Enabled: true},
					Command:             config.binary, Args: config.args, Languages: []string{config.language}, MaxParallel: 2,
					HealthCheck: []semtypes.HealthCheckSpec{{Strategy: semtypes.HealthCheckLSP, CMD: &semtypes.CMDHealthCheckSpec{Args: config.args}}},
				}, nil)}
				manager.RegisterProvider(providers[i])
			}
			defer func() {
				if err := manager.Close(); err != nil {
					t.Errorf("manager cleanup: %v", err)
				}
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			results, err := manager.EnrichAll(ctx, graph, map[string]string{"real": root})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 || results[0].Provider != "real-"+server.language {
				t.Fatalf("unexpected providers: %+v", results)
			}
			if err := manager.checkProvider(ctx, providers[selected], root); err != nil {
				t.Fatal(err)
			}
			for i, provider := range providers {
				want := int64(0)
				if i == selected {
					want = 1
				}
				if provider.checks.Load() != want {
					t.Fatalf("%s deep probes=%d, want %d", provider.Name(), provider.checks.Load(), want)
				}
				if i != selected && provider.Client() != nil {
					t.Fatalf("unrelated %s started a client", provider.Name())
				}
			}
			provider := providers[selected]
			if err := provider.EnsureFileOpen(root, server.file); err != nil {
				t.Fatal(err)
			}
			var symbols json.RawMessage
			uri := lspuri.PathToURI(filepath.Join(root, server.file))
			if err := provider.Client().Call("textDocument/documentSymbol", map[string]any{
				"textDocument": map[string]string{"uri": uri},
			}, &symbols); err != nil {
				t.Fatal(err)
			}
			var tree []struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(symbols, &tree); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, symbol := range tree {
				found = found || symbol.Name == server.symbol
			}
			if !found {
				t.Fatalf("expected real symbol %q, got %s", server.symbol, symbols)
			}
			if err := manager.Close(); err != nil {
				t.Fatalf("final process cleanup: %v", err)
			}
		})
	}
}
