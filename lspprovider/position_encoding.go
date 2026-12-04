package lspprovider

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/lspclient"
)

const (
	lspPositionEncodingUTF8            = "utf-8"
	lspPositionEncodingUTF16           = "utf-16"
	lspPositionEncodingUTF32           = "utf-32"
	invalidLSPPositionEncodingMessage  = "unsupported LSP position encoding"
	documentSnapshotMismatchMessage    = "source bytes differ from the active LSP document snapshot"
	invalidLSPDocumentTextMessage      = "LSP document text is not valid UTF-8"
	convertPublicSourcePositionError   = "convert public source position %d:%d to LSP: %w"
	convertLSPRangeStartError          = "convert LSP range start: %w"
	convertLSPRangeEndError            = "convert LSP range end: %w"
	invalidReversedLSPRangeError       = "invalid reversed LSP range: %d:%d-%d:%d"
	mapLSPReferenceRangeError          = "map LSP reference range for %s: %w"
	convertLSPCallRangeStartError      = "convert LSP call range start: %w"
	convertLSPCallRangeEndError        = "convert LSP call range end: %w"
	invalidReversedLSPCallRangeError   = "invalid reversed LSP call range: %d:%d-%d:%d"
	readLSPCallRangeSourceError        = "read LSP call range source %s: %w"
	mapLSPCallRangeError               = "map LSP call range: %w"
	initializeLSPPositionEncodingError = "initialize position encoding: %w"
)

var errInvalidLSPPositionEncoding = errors.New(invalidLSPPositionEncodingMessage)

func parseLSPPositionEncoding(value string) (basetypes.SourcePositionEncoding, error) {
	switch value {
	case "", lspPositionEncodingUTF16:
		return basetypes.SourcePositionEncodingUTF16, nil
	case lspPositionEncodingUTF8:
		return basetypes.SourcePositionEncodingUTF8, nil
	case lspPositionEncodingUTF32:
		return basetypes.SourcePositionEncodingUTF32, nil
	default:
		return 0, fmt.Errorf("%w: %q", errInvalidLSPPositionEncoding, value)
	}
}

func (p *Provider) negotiatedPositionEncoding() basetypes.SourcePositionEncoding {
	p.capsMu.RLock()
	encoding := p.positionEncoding
	p.capsMu.RUnlock()
	if encoding == 0 {
		return basetypes.SourcePositionEncodingUTF16
	}
	return encoding
}

func (p *Provider) lspPositionForDoc(doc *DocHandle, line, sourceColumn int) (lspclient.Position, error) {
	if doc == nil || doc.coordinates == nil {
		return lspclient.Position{}, errDocumentSnapshotMismatch
	}
	p.docMu.RLock()
	opened, ok := p.openSnapshots[doc.AbsPath]
	active := p.openDocs[doc.AbsPath]
	p.docMu.RUnlock()
	if !active || !ok || !bytes.Equal(opened, doc.source) {
		return lspclient.Position{}, errDocumentSnapshotMismatch
	}
	publicLine := basetypes.SourceLineFromZeroBased(line)
	character, err := doc.coordinates.EncodedCharacterFromPublicPosition(publicLine, sourceColumn, p.negotiatedPositionEncoding())
	if err != nil {
		return lspclient.Position{}, fmt.Errorf(convertPublicSourcePositionError, line, sourceColumn, err)
	}
	return lspclient.Position{Line: line, Character: character}, nil
}

// sourceForLSPResponse uses the exact open-document bytes when available and disk bytes otherwise.
func (p *Provider) sourceForLSPResponse(absPath string) ([]byte, error) {
	p.docMu.RLock()
	if p.openDocs[absPath] {
		if source, ok := p.openSnapshots[absPath]; ok {
			copyOfSource := cloneSource(source)
			p.docMu.RUnlock()
			return copyOfSource, nil
		}
		p.docMu.RUnlock()
		return nil, errDocumentSnapshotMismatch
	}
	p.docMu.RUnlock()
	return os.ReadFile(absPath)
}

func (p *Provider) publicPositionsFromLSPRange(absPath string, rangeValue lspclient.Range) (basetypes.LexicalPosition, basetypes.LexicalPosition, error) {
	source, err := p.sourceForLSPResponse(absPath)
	if err != nil {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, err
	}
	coordinates := basetypes.NewSourceCoordinateMap(source)
	encoding := p.negotiatedPositionEncoding()
	start, err := coordinates.PublicPositionFromEncodedPosition(rangeValue.Start.Line, rangeValue.Start.Character, encoding)
	if err != nil {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, fmt.Errorf(convertLSPRangeStartError, err)
	}
	end, err := coordinates.PublicPositionFromEncodedPosition(rangeValue.End.Line, rangeValue.End.Character, encoding)
	if err != nil {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, fmt.Errorf(convertLSPRangeEndError, err)
	}
	if end.Line < start.Line || (end.Line == start.Line && end.Column < start.Column) {
		return basetypes.LexicalPosition{}, basetypes.LexicalPosition{}, fmt.Errorf(invalidReversedLSPRangeError, start.Line, start.Column, end.Line, end.Column)
	}
	return start, end, nil
}

func absoluteResponsePath(repoRoot, relativePath string) string {
	if filepath.IsAbs(relativePath) {
		return filepath.Clean(relativePath)
	}
	return filepath.Join(repoRoot, relativePath)
}
