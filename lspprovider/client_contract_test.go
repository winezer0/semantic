package lspprovider

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// TestClientHooks checks reverse requests, diagnostic publication and dynamic capabilities.
func TestClientHooks(t *testing.T) {
	client, in, out, cleanup := newPipedClient(t)
	defer cleanup()
	p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	p.installClientHooks(client)
	root, _, _ := providerGraph(t)
	abs := filepath.Join(root, "sample.go")
	write := func(method string, params any, request bool) map[string]any {
		message := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if request {
			message["id"] = 17
		}
		body, err := json.Marshal(message)
		require.NoError(t, err)
		_, err = fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(body), body)
		require.NoError(t, err)
		if !request {
			return nil
		}
		response, ok := readFramed(in)
		require.True(t, ok)
		var value map[string]any
		require.NoError(t, json.Unmarshal(response, &value))
		require.Equal(t, float64(17), value["id"])
		return value
	}
	write("workspace/configuration", nil, true)
	registration := map[string]any{"registrations": []any{map[string]any{"id": "fixture", "method": "fixture/dynamic"}}}
	write("client/registerCapability", registration, true)
	require.True(t, p.Supports("fixture/dynamic"))
	write("client/unregisterCapability", map[string]any{"unregisterations": []any{map[string]any{"id": "fixture", "method": "fixture/dynamic"}}}, true)
	require.False(t, p.Supports("fixture/dynamic"))
	write("client/registerCapability", registration, false)
	write("client/unregisterCapability", map[string]any{"unregisterations": []any{map[string]any{"id": "fixture"}}}, false)
	write("window/workDoneProgress/create", map[string]any{"token": "fixture"}, true)
	write("$/progress", map[string]any{"token": "fixture", "value": map[string]any{"kind": "begin"}}, false)
	write("workspace/configuration", nil, true)
	p.progressMu.RLock()
	require.True(t, p.activeProgress["fixture"])
	p.progressMu.RUnlock()
	p.initTimeout = time.Millisecond
	require.Error(t, p.WaitUntilReady())
	write("$/progress", map[string]any{"token": "fixture", "value": map[string]any{"kind": "end"}}, false)
	write("workspace/configuration", nil, true)
	p.progressMu.RLock()
	require.Empty(t, p.activeProgress)
	p.progressMu.RUnlock()
	var gotPath string
	p.SetDiagnosticsHook(func(path string, diags []lspclient.Diagnostic) { gotPath = path })
	write("textDocument/publishDiagnostics", map[string]any{"uri": pathToURI(abs), "diagnostics": []any{map[string]any{"message": "fixture diagnostic"}}}, false)
	write("workspace/configuration", nil, true)
	require.Equal(t, abs, gotPath)
	diagnostics, ok := p.LastDiagnostics(abs)
	require.True(t, ok)
	require.Equal(t, "fixture diagnostic", diagnostics[0].Message)
	snapshot := p.DiagnosticsSnapshot()
	snapshot[abs][0].Message = "changed"
	diagnostics, _ = p.LastDiagnostics(abs)
	require.Equal(t, "fixture diagnostic", diagnostics[0].Message)
	require.Equal(t, diagnostics, p.WaitForDiagnostics(abs, time.Millisecond))
	require.Nil(t, p.WaitForDiagnostics("absent", time.Millisecond))
	_, ok = p.LastDiagnostics("absent")
	require.False(t, ok)
	ready := make(chan []lspclient.Diagnostic, 1)
	full := make(chan []lspclient.Diagnostic, 1)
	full <- nil
	p.diagWaiters[abs] = []chan []lspclient.Diagnostic{ready, full}
	p.fanoutDiagnostics(abs, diagnostics)
	require.Equal(t, diagnostics, <-ready)
	write("textDocument/publishDiagnostics", "malformed", false)
	write("textDocument/publishDiagnostics", map[string]any{"uri": "relative.go"}, false)
	write("window/logMessage", nil, false)
	write("workspace/configuration", nil, true)
	p.applyRegistrations(json.RawMessage("invalid"))
	p.applyUnregistrations(json.RawMessage("invalid"))
}

// TestInitializeClientAndOptions validates initialization publication and protocol errors.
func TestInitializeClientAndOptions(t *testing.T) {
	for _, failure := range []bool{false, true} {
		server := newFakeLSPServer()
		server.handle("initialize", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
			if failure {
				return nil, &lspclient.JSONRPCError{Code: -32001, Message: "initialize rejected"}
			}
			var value lspclient.InitializeParams
			require.NoError(t, json.Unmarshal(params, &value))
			require.JSONEq(t, `{"fixture":true}`, string(value.InitializationOptions))
			require.Equal(t, []string{"utf-8", "utf-16", "utf-32"}, value.Capabilities.General.PositionEncodings)
			return lspclient.InitializeResult{Capabilities: lspclient.ServerCapabilities{HoverProvider: true, PositionEncoding: "utf-8"}}, nil
		})
		p, cleanup := providerWithFakeServer(t, server, []string{"go"})
		p.spec = &semtypes.LSPProviderConfig{InitializationOptions: json.RawMessage(`{"fixture":true}`)}
		p.initDelay = time.Millisecond
		p.workspaceFolders = []string{t.TempDir()}
		err := p.initializeClient(p.client, t.TempDir())
		if failure {
			require.EqualError(t, err, "initialize: LSP error -32001: initialize rejected")
		} else {
			require.NoError(t, err)
			require.True(t, p.Supports("textDocument/hover"))
			require.Equal(t, basetypes.SourcePositionEncodingUTF8, p.negotiatedPositionEncoding())
		}
		cleanup()
	}
	require.Nil(t, effectiveInitializationOptions(nil))
}

// TestUtilityBoundaries preserves path, command fallback and one-based column behavior.
func TestUtilityBoundaries(t *testing.T) {
	for _, value := range []struct {
		source       string
		line         int
		name         string
		column, want int
	}{
		{"a\n  Target()", 2, "Target", 0, 3}, {"a", 5, "a", 0, 0}, {"a", 0, "a", 0, 0}, {"a", 1, "missing", 0, 0}, {"a", 1, "", 0, 0}, {"", 1, "a", 0, 0}, {"a", 1, "a", 7, 1}, {"é target", 1, "target", 2, 4},
	} {
		require.Equal(t, value.want, IdentifierColumn([]byte(value.source), value.line, value.name, value.column))
	}
	require.Equal(t, "Target", ExtractSymbolName("extern::pkg.Target"))
	require.Empty(t, URIToAbsLocalPath(""))
	require.Empty(t, URIToAbsLocalPath("relative"))
	abs := filepath.Join(t.TempDir(), "sample.go")
	require.Equal(t, abs, URIToAbsLocalPath(abs))
	require.Equal(t, abs, URIToAbsLocalPath(pathToURI(abs)))
	require.Equal(t, filepath.Join("root", "file"), joinPath("root", "file"))
	require.Nil(t, buildWorkspaceFolders("root", nil))
	require.Len(t, buildWorkspaceFolders("root", []string{"", "additional"}), 2)
	command, args := lookupFinalCmd("missing-fixture", nil, []semtypes.ServerAlt{{Command: "missing-alt"}, {Command: "go", Args: []string{"version"}}})
	require.Equal(t, "go", command)
	require.Equal(t, []string{"version"}, args)
	command, args = lookupFinalCmd("missing-fixture", []string{"x"}, nil)
	require.Equal(t, "missing-fixture", command)
	require.Equal(t, []string{"x"}, args)
	require.False(t, staticCapBool(nil))
	require.False(t, staticCapBool(false))
	require.True(t, staticCapBool(struct{}{}))
	require.False(t, dynamicCapRegistered(nil, "x"))
	require.False(t, dynamicCapRegistered(map[string]lspclient.Registration{"x": {Method: "y"}}, "x"))
}
