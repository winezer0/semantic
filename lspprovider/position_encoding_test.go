package lspprovider

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/lspclient"
)

func TestParseAndDefaultLSPPositionEncoding(t *testing.T) {
	for _, test := range []struct {
		value string
		want  basetypes.SourcePositionEncoding
		bad   bool
	}{
		{value: "", want: basetypes.SourcePositionEncodingUTF16},
		{value: "utf-16", want: basetypes.SourcePositionEncodingUTF16},
		{value: "utf-8", want: basetypes.SourcePositionEncodingUTF8},
		{value: "utf-32", want: basetypes.SourcePositionEncodingUTF32},
		{value: "unknown", bad: true},
	} {
		got, err := parseLSPPositionEncoding(test.value)
		if test.bad {
			if !errors.Is(err, errInvalidLSPPositionEncoding) {
				t.Errorf("parseLSPPositionEncoding(%q) error = %v, want unsupported encoding", test.value, err)
			}
			continue
		}
		if err != nil || got != test.want {
			t.Errorf("parseLSPPositionEncoding(%q) = %v, %v; want %v", test.value, got, err, test.want)
		}
	}
	if got := (&Provider{}).negotiatedPositionEncoding(); got != basetypes.SourcePositionEncodingUTF16 {
		t.Fatalf("default negotiated encoding = %v, want UTF-16", got)
	}
}

func TestDefinitionEncodesPublicByteColumnUsingNegotiatedLSPUnit(t *testing.T) {
	for _, test := range []struct {
		name     string
		encoding basetypes.SourcePositionEncoding
		wantChar int
	}{
		{name: "UTF-8", encoding: basetypes.SourcePositionEncodingUTF8, wantChar: 7},
		{name: "UTF-16", encoding: basetypes.SourcePositionEncodingUTF16, wantChar: 3},
		{name: "UTF-32", encoding: basetypes.SourcePositionEncodingUTF32, wantChar: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, "unicode.go"), []byte("你好 target\n"), 0o600))
			server := newFakeLSPServer()
			server.handle("textDocument/definition", func(params json.RawMessage) (any, *lspclient.JSONRPCError) {
				var request lspclient.TextDocumentPositionParams
				require.NoError(t, json.Unmarshal(params, &request))
				require.Equal(t, 0, request.Position.Line)
				require.Equal(t, test.wantChar, request.Position.Character)
				return nil, nil
			})
			provider, cleanup := providerWithFakeServer(t, server, []string{"go"})
			defer cleanup()
			provider.capsMu.Lock()
			provider.positionEncoding = test.encoding
			provider.capsMu.Unlock()
			_, err := provider.Definition(root, "unicode.go", 0, 8)
			require.NoError(t, err)
		})
	}
}

func TestAcquireDocRejectsChangedDiskBytesWhileOpenSnapshotIsActive(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unicode.go")
	require.NoError(t, os.WriteFile(path, []byte("你好 target\n"), 0o600))
	provider, cleanup := providerWithFakeServer(t, newFakeLSPServer(), []string{"go"})
	defer cleanup()
	handle, err := provider.AcquireDoc(root, "unicode.go")
	require.NoError(t, err)
	defer provider.ReleaseDoc(handle)

	source := provider.GetSource(root, "unicode.go")
	source[0] = 'x'
	require.Equal(t, []byte("你好 target\n"), handle.source)

	require.NoError(t, os.WriteFile(path, []byte("changed text\n"), 0o600))
	_, err = provider.AcquireDoc(root, "unicode.go")
	require.ErrorIs(t, err, errDocumentSnapshotMismatch)
}

func TestLSPDocumentBoundariesRejectInvalidUTF8WithoutSendingChangedText(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "invalid.go")
	require.NoError(t, os.WriteFile(path, []byte{0xff, '\n'}, 0o600))
	server := newFakeLSPServer()
	provider, cleanup := providerWithFakeServer(t, server, []string{"go"})
	defer cleanup()
	_, err := provider.AcquireDoc(root, "invalid.go")
	require.ErrorIs(t, err, errInvalidLSPDocumentText)
	require.NotContains(t, server.notifications(), "textDocument/didOpen")

	err = provider.PushSimulatedContent(path, string([]byte{0xff}))
	require.ErrorIs(t, err, errInvalidLSPDocumentText)
	require.NotContains(t, server.notifications(), "textDocument/didChange")
}

func TestLSPResponseUsesOpenSnapshotAndReturnsOwnedBytes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unicode.go")
	original := []byte("你好 target\n")
	require.NoError(t, os.WriteFile(path, original, 0o600))
	provider, cleanup := providerWithFakeServer(t, newFakeLSPServer(), []string{"go"})
	defer cleanup()
	handle, err := provider.AcquireDoc(root, "unicode.go")
	require.NoError(t, err)
	defer provider.ReleaseDoc(handle)

	require.NoError(t, os.WriteFile(path, []byte("changed on disk\n"), 0o600))
	responseSource, err := provider.sourceForLSPResponse(path)
	require.NoError(t, err)
	require.Equal(t, original, responseSource)
	responseSource[0] = 'x'
	responseSource, err = provider.sourceForLSPResponse(path)
	require.NoError(t, err)
	require.Equal(t, original, responseSource, "response conversion must not expose or mutate the retained snapshot")

	missing := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	missing.openDocs = map[string]bool{path: true}
	_, err = missing.sourceForLSPResponse(path)
	require.ErrorIs(t, err, errDocumentSnapshotMismatch)
}

func TestLSPPositionMappingRejectsInvalidPublicAndResponseRanges(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unicode.go")
	require.NoError(t, os.WriteFile(path, []byte("你好 target\n"), 0o600))
	provider, cleanup := providerWithFakeServer(t, newFakeLSPServer(), []string{"go"})
	defer cleanup()
	handle, err := provider.AcquireDoc(root, "unicode.go")
	require.NoError(t, err)
	_, err = provider.lspPositionForDoc(handle, 0, 999)
	require.ErrorIs(t, err, basetypes.ErrInvalidSourceCoordinate)
	require.NoError(t, provider.ReleaseDoc(handle))
	_, err = provider.lspPositionForDoc(handle, 0, 8)
	require.ErrorIs(t, err, errDocumentSnapshotMismatch)

	provider.capsMu.Lock()
	provider.positionEncoding = basetypes.SourcePositionEncodingUTF8
	provider.capsMu.Unlock()
	for _, responseRange := range []lspclient.Range{
		{Start: lspclient.Position{Line: 0, Character: 5}, End: lspclient.Position{Line: 0, Character: 4}},
		{Start: lspclient.Position{Line: 0, Character: 0}, End: lspclient.Position{Line: 0, Character: 999}},
	} {
		if _, _, err := provider.publicPositionsFromLSPRange(path, responseRange); err == nil {
			t.Errorf("publicPositionsFromLSPRange(%#v) succeeded for invalid range", responseRange)
		}
	}
	if got := absoluteResponsePath(root, "nested/file.go"); got != filepath.Join(root, "nested", "file.go") {
		t.Fatalf("relative response path = %q", got)
	}
	if got := absoluteResponsePath(root, path); got != path {
		t.Fatalf("absolute response path = %q, want %q", got, path)
	}
}

func TestLSPResponseRangesMapToUTF8ByteColumns(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unicode.go")
	require.NoError(t, os.WriteFile(path, []byte("你好 🚀target\n"), 0o600))
	provider := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	for _, test := range []struct {
		name     string
		encoding basetypes.SourcePositionEncoding
		start    int
		end      int
	}{
		{name: "UTF-8", encoding: basetypes.SourcePositionEncodingUTF8, start: 11, end: 17},
		{name: "UTF-16", encoding: basetypes.SourcePositionEncodingUTF16, start: 5, end: 11},
		{name: "UTF-32", encoding: basetypes.SourcePositionEncodingUTF32, start: 4, end: 10},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider.capsMu.Lock()
			provider.positionEncoding = test.encoding
			provider.capsMu.Unlock()
			start, end, err := provider.publicPositionsFromLSPRange(path, lspclient.Range{
				Start: lspclient.Position{Line: 0, Character: test.start},
				End:   lspclient.Position{Line: 0, Character: test.end},
			})
			require.NoError(t, err)
			require.Equal(t, basetypes.LexicalPosition{Line: 1, Column: 12}, start)
			require.Equal(t, basetypes.LexicalPosition{Line: 1, Column: 18}, end)
		})
	}
}
