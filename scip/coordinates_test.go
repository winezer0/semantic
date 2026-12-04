package scip

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/scipclient"
)

func TestSCIPDocumentSourceUsesDeclaredDiskEncodingAndRejectsUnsafeSources(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("source from disk"), 0o600); err != nil {
		t.Fatal(err)
	}

	source, ok, err := scipDocumentSource(root, "main.go", scipclient.SCIPDocument{}, &scipclient.SCIPMetadata{TextDocumentEncoding: scipclient.SCIPTextEncodingUTF8})
	if err != nil || !ok || string(source) != "source from disk" {
		t.Fatalf("UTF-8 disk source = %q, %t, %v", source, ok, err)
	}
	for _, test := range []struct {
		name     string
		path     string
		metadata *scipclient.SCIPMetadata
	}{
		{name: "UTF-16 disk encoding is unsupported", path: "main.go", metadata: &scipclient.SCIPMetadata{TextDocumentEncoding: scipclient.SCIPTextEncodingUTF16}},
		{name: "unknown disk encoding is unsupported", path: "main.go", metadata: &scipclient.SCIPMetadata{TextDocumentEncoding: scipclient.SCIPTextEncoding(99)}},
		{name: "path traversal is rejected", path: "../outside.go"},
		{name: "missing source remains unavailable", path: "missing.go"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if source, ok, err := scipDocumentSource(root, test.path, scipclient.SCIPDocument{}, test.metadata); err == nil || ok || source != nil {
				t.Fatalf("scipDocumentSource() = %q, %t, %v; want unavailable source and error", source, ok, err)
			}
		})
	}
}

func TestSCIPOccurrencePublicRangeConvertsAndRejectsInvalidRanges(t *testing.T) {
	tests := []struct {
		name       string
		source     string
		occurrence *scipclient.SCIPOccurrence
		encoding   scipclient.SCIPPositionEncoding
		wantStart  basetypes.LexicalPosition
		wantEnd    basetypes.LexicalPosition
		wantError  bool
	}{
		{
			name:       "UTF-8 protocol bytes",
			source:     "你好 target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 7, 0, 13}},
			encoding:   scipclient.SCIPPositionEncodingUTF8,
			wantStart:  basetypes.LexicalPosition{Line: 1, Column: 8},
			wantEnd:    basetypes.LexicalPosition{Line: 1, Column: 14},
		},
		{
			name:       "UTF-16 protocol units",
			source:     "你好 target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 3, 0, 9}},
			encoding:   scipclient.SCIPPositionEncodingUTF16,
			wantStart:  basetypes.LexicalPosition{Line: 1, Column: 8},
			wantEnd:    basetypes.LexicalPosition{Line: 1, Column: 14},
		},
		{
			name:       "UTF-32 protocol code points",
			source:     "🚀 target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 2, 0, 8}},
			encoding:   scipclient.SCIPPositionEncodingUTF32,
			wantStart:  basetypes.LexicalPosition{Line: 1, Column: 6},
			wantEnd:    basetypes.LexicalPosition{Line: 1, Column: 12},
		},
		{
			name:       "unambiguous unspecified ASCII range",
			source:     "target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 0, 0, 6}},
			encoding:   scipclient.SCIPPositionEncodingUnspecified,
			wantStart:  basetypes.LexicalPosition{Line: 1, Column: 1},
			wantEnd:    basetypes.LexicalPosition{Line: 1, Column: 7},
		},
		{
			name:       "ambiguous unspecified range",
			source:     "🚀 target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 3, 0, 8}},
			encoding:   scipclient.SCIPPositionEncodingUnspecified,
			wantError:  true,
		},
		{
			name:       "unsupported encoding",
			source:     "target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 0, 0, 6}},
			encoding:   scipclient.SCIPPositionEncoding(99),
			wantError:  true,
		},
		{
			name:       "reversed range",
			source:     "target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 4, 0, 3}},
			encoding:   scipclient.SCIPPositionEncodingUTF8,
			wantError:  true,
		},
		{
			name:       "range outside source",
			source:     "target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 0, 0, 7}},
			encoding:   scipclient.SCIPPositionEncodingUTF8,
			wantError:  true,
		},
		{
			name:       "missing range",
			source:     "target",
			occurrence: &scipclient.SCIPOccurrence{Range: []int32{0, 0}},
			encoding:   scipclient.SCIPPositionEncodingUTF8,
			wantError:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			coordinates := basetypes.NewSourceCoordinateMap([]byte(test.source))
			start, end, err := scipOccurrencePublicRange(test.occurrence, coordinates, test.encoding)
			if test.wantError {
				if err == nil {
					t.Fatalf("scipOccurrencePublicRange() = %#v-%#v, want error", start, end)
				}
				return
			}
			if err != nil || start != test.wantStart || end != test.wantEnd {
				t.Fatalf("scipOccurrencePublicRange() = %#v-%#v, %v; want %#v-%#v", start, end, err, test.wantStart, test.wantEnd)
			}
		})
	}
	if _, _, err := scipOccurrencePublicRange(nil, basetypes.NewSourceCoordinateMap([]byte("x")), scipclient.SCIPPositionEncodingUTF8); err == nil {
		t.Fatal("nil occurrence should be rejected")
	}
	if _, _, err := scipOccurrencePublicRange(&scipclient.SCIPOccurrence{Range: []int32{0, 0, 0, 1}}, nil, scipclient.SCIPPositionEncodingUTF8); err == nil {
		t.Fatal("nil coordinate map should be rejected")
	}
}
