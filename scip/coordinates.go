package scip

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/scipclient"
)

const (
	scipDiskTextUTF16UnsupportedError    = "SCIP disk text encoding is UTF-16; the source reader only accepts UTF-8"
	unsupportedSCIPDiskTextEncodingError = "unsupported SCIP disk text encoding %d"
	scipDocumentPathEscapesRootError     = "SCIP document path escapes project root: %q"
	invalidReversedSCIPRangeError        = "invalid reversed SCIP range: %d:%d-%d:%d"
)

func scipDocumentSource(repoRoot, relativePath string, document scipclient.SCIPDocument, metadata *scipclient.SCIPMetadata) ([]byte, bool, error) {
	if document.HasText() {
		return []byte(document.Text), true, nil
	}
	if metadata != nil {
		switch metadata.TextDocumentEncoding {
		case scipclient.SCIPTextEncodingUTF16:
			return nil, false, fmt.Errorf("%s", scipDiskTextUTF16UnsupportedError)
		case scipclient.SCIPTextEncodingUnspecified, scipclient.SCIPTextEncodingUTF8:
		default:
			return nil, false, fmt.Errorf(unsupportedSCIPDiskTextEncodingError, metadata.TextDocumentEncoding)
		}
	}
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, false, err
	}
	path := filepath.Join(root, filepath.FromSlash(relativePath))
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, false, fmt.Errorf(scipDocumentPathEscapesRootError, relativePath)
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	return source, true, nil
}

func scipOccurrencePublicRange(occurrence *scipclient.SCIPOccurrence, coordinates *basetypes.SourceCoordinateMap, encoding scipclient.SCIPPositionEncoding) (basetypes.LexicalPosition, basetypes.LexicalPosition, error) {
	startLine, startCharacter, endLine, endCharacter, ok := occurrence.RangePositions()
	if !ok {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, basetypes.ErrInvalidSourceCoordinate
	}
	if coordinates == nil {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, basetypes.ErrInvalidSourceCoordinate
	}
	var start, end basetypes.LexicalPosition
	var err error
	switch encoding {
	case scipclient.SCIPPositionEncodingUTF8:
		start, err = coordinates.PublicPositionFromEncodedPosition(startLine, startCharacter, basetypes.SourcePositionEncodingUTF8)
		if err == nil {
			end, err = coordinates.PublicPositionFromEncodedPosition(endLine, endCharacter, basetypes.SourcePositionEncodingUTF8)
		}
	case scipclient.SCIPPositionEncodingUTF16:
		start, err = coordinates.PublicPositionFromEncodedPosition(startLine, startCharacter, basetypes.SourcePositionEncodingUTF16)
		if err == nil {
			end, err = coordinates.PublicPositionFromEncodedPosition(endLine, endCharacter, basetypes.SourcePositionEncodingUTF16)
		}
	case scipclient.SCIPPositionEncodingUTF32:
		start, err = coordinates.PublicPositionFromEncodedPosition(startLine, startCharacter, basetypes.SourcePositionEncodingUTF32)
		if err == nil {
			end, err = coordinates.PublicPositionFromEncodedPosition(endLine, endCharacter, basetypes.SourcePositionEncodingUTF32)
		}
	case scipclient.SCIPPositionEncodingUnspecified:
		start, end, err = coordinates.PublicRangeFromUnspecifiedEncoding(startLine, startCharacter, endLine, endCharacter)
	default:
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, basetypes.ErrInvalidSourcePositionEncoding
	}
	if err != nil {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, err
	}
	if end.Line < start.Line || (end.Line == start.Line && end.Column < start.Column) {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, fmt.Errorf(invalidReversedSCIPRangeError, start.Line, start.Column, end.Line, end.Column)
	}
	return start, end, nil
}
