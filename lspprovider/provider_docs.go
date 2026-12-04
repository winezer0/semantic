package lspprovider

import (
	"bytes"
	"errors"
	"github.com/winezer0/semantic/lspclient"
	"os"
	"path/filepath"
	"unicode/utf8"
)

var errDocumentSnapshotMismatch = errors.New(documentSnapshotMismatchMessage)
var errInvalidLSPDocumentText = errors.New(invalidLSPDocumentTextMessage)

func cloneSource(source []byte) []byte {
	return append([]byte(nil), source...)
}

// readSource 读取文件内容并写入 Provider 级缓存，加写锁保护并发。
func (p *Provider) readSource(repoRoot, relPath string) ([]byte, error) {
	absPath := filepath.Join(repoRoot, relPath)
	content, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	p.docMu.Lock()
	if p.openDocs[absPath] {
		opened, ok := p.openSnapshots[absPath]
		if !ok || !bytes.Equal(opened, content) {
			p.docMu.Unlock()
			return nil, errDocumentSnapshotMismatch
		}
	}
	if p.sourceCache == nil {
		p.sourceCache = map[string][]byte{}
	}
	p.sourceCache[absPath] = cloneSource(content)
	p.docMu.Unlock()
	return content, nil
}

// openDocument opens a document using one synchronized client snapshot.
func (p *Provider) openDocument(repoRoot, relPath string, content []byte) error {
	// JSON serialization replaces invalid UTF-8, so reject it before the server can receive bytes that differ from this snapshot.
	if !utf8.Valid(content) {
		return errInvalidLSPDocumentText
	}
	absPath := filepath.Join(repoRoot, relPath)
	p.docMu.Lock()
	if p.openDocs == nil {
		p.openDocs = map[string]bool{}
	}
	if p.docVersions == nil {
		p.docVersions = map[string]int{}
	}
	if p.openDocs[absPath] {
		opened, ok := p.openSnapshots[absPath]
		p.docMu.Unlock()
		if !ok || !bytes.Equal(opened, content) {
			return errDocumentSnapshotMismatch
		}
		return nil
	}
	if p.openSnapshots == nil {
		p.openSnapshots = map[string][]byte{}
	}
	if err := p.notify("textDocument/didOpen", lspclient.DidOpenTextDocumentParams{
		TextDocument: lspclient.TextDocumentItem{
			URI:        pathToURI(absPath),
			LanguageID: LanguageIDForPath(absPath),
			Version:    1,
			Text:       string(content),
		},
	}); err != nil {
		p.docMu.Unlock()
		return err
	}
	p.openDocs[absPath] = true
	p.docVersions[absPath] = 1
	p.openSnapshots[absPath] = cloneSource(content)
	if p.sourceCache == nil {
		p.sourceCache = map[string][]byte{}
	}
	p.sourceCache[absPath] = cloneSource(content)
	p.docMu.Unlock()
	return nil
}

// closeDocument closes a document on the current client.
func (p *Provider) closeDocument(repoRoot, relPath string) error {
	absPath := filepath.Join(repoRoot, relPath)
	p.docMu.Lock()
	if !p.openDocs[absPath] {
		p.docMu.Unlock()
		return nil
	}
	if err := p.notify("textDocument/didClose", lspclient.DidCloseTextDocumentParams{
		TextDocument: lspclient.TextDocumentIdentifier{URI: pathToURI(absPath)},
	}); err != nil {
		p.docMu.Unlock()
		return err
	}
	delete(p.openDocs, absPath)
	delete(p.docVersions, absPath)
	delete(p.openSnapshots, absPath)
	p.docMu.Unlock()
	return nil
}

// notify retains one client snapshot across concurrent reconnect or close.
func (p *Provider) notify(method string, params any) error {
	client := p.Client()
	if client == nil {
		return errProviderClosed
	}
	return client.Notify(method, params)
}

// enrichOpenDoc 在指定客户端上执行一次 didOpen。
func (p *Provider) enrichOpenDoc(client *lspclient.Client, absPath string, content []byte) error {
	return client.Notify("textDocument/didOpen", lspclient.DidOpenTextDocumentParams{
		TextDocument: lspclient.TextDocumentItem{
			URI:        pathToURI(absPath),
			LanguageID: LanguageIDForPath(absPath),
			Version:    1,
			Text:       string(content),
		},
	})
}

// enrichCloseDoc 在指定客户端上执行一次 didClose。
func (p *Provider) enrichCloseDoc(client *lspclient.Client, absPath string) error {
	return client.Notify("textDocument/didClose", lspclient.DidCloseTextDocumentParams{
		TextDocument: lspclient.TextDocumentIdentifier{URI: pathToURI(absPath)},
	})
}

// reopenCachedDocuments 在重连后恢复运行时持有的打开文档。
func (p *Provider) reopenCachedDocuments(client *lspclient.Client) error {
	p.docMu.RLock()
	type documentSnapshot struct {
		path    string
		content []byte
	}
	documents := make([]documentSnapshot, 0, len(p.docRefs))
	for absPath, count := range p.docRefs {
		if count > 0 {
			content, ok := p.openSnapshots[absPath]
			if !ok {
				content, ok = p.sourceCache[absPath]
			}
			if !ok {
				p.docMu.RUnlock()
				return errDocumentSnapshotMismatch
			}
			documents = append(documents, documentSnapshot{path: absPath, content: cloneSource(content)})
		}
	}
	p.docMu.RUnlock()
	for _, document := range documents {
		if err := p.enrichOpenDoc(client, document.path, document.content); err != nil {
			return err
		}
		p.docMu.Lock()
		if p.openDocs == nil {
			p.openDocs = map[string]bool{}
		}
		if p.docVersions == nil {
			p.docVersions = map[string]int{}
		}
		if p.openSnapshots == nil {
			p.openSnapshots = map[string][]byte{}
		}
		p.openDocs[document.path] = true
		p.docVersions[document.path] = 1
		p.openSnapshots[document.path] = cloneSource(document.content)
		p.docMu.Unlock()
	}
	return nil
}
