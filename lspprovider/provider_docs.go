package lspprovider

import (
	"os"
	"path/filepath"

	"github.com/winezer0/semantic/lspclient"
)

// readSource 读取文件内容并写入 Provider 级缓存，加写锁保护并发。
func (p *Provider) readSource(repoRoot, relPath string) ([]byte, error) {
	absPath := filepath.Join(repoRoot, relPath)
	content, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	p.docMu.Lock()
	if p.sourceCache == nil {
		p.sourceCache = map[string][]byte{}
	}
	p.sourceCache[absPath] = content
	p.docMu.Unlock()
	return content, nil
}

// openDocument 在底层客户端中打开指定文档。
func (p *Provider) openDocument(repoRoot, relPath string, content []byte) error {
	absPath := filepath.Join(repoRoot, relPath)
	p.docMu.Lock()
	if p.openDocs == nil {
		p.openDocs = map[string]bool{}
	}
	if p.docVersions == nil {
		p.docVersions = map[string]int{}
	}
	if p.openDocs[absPath] {
		p.docMu.Unlock()
		return nil
	}
	p.openDocs[absPath] = true
	p.docVersions[absPath] = 1
	p.docMu.Unlock()
	return p.client.Notify("textDocument/didOpen", lspclient.DidOpenTextDocumentParams{
		TextDocument: lspclient.TextDocumentItem{
			URI:        pathToURI(absPath),
			LanguageID: LanguageIDForPath(absPath),
			Version:    1,
			Text:       string(content),
		},
	})
}

// closeDocument 在底层客户端中关闭指定文档。
func (p *Provider) closeDocument(repoRoot, relPath string) error {
	absPath := filepath.Join(repoRoot, relPath)
	p.docMu.Lock()
	if !p.openDocs[absPath] {
		p.docMu.Unlock()
		return nil
	}
	delete(p.openDocs, absPath)
	delete(p.docVersions, absPath)
	p.docMu.Unlock()
	return p.client.Notify("textDocument/didClose", lspclient.DidCloseTextDocumentParams{
		TextDocument: lspclient.TextDocumentIdentifier{URI: pathToURI(absPath)},
	})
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
	paths := make([]string, 0, len(p.docRefs))
	for absPath, count := range p.docRefs {
		if count > 0 {
			paths = append(paths, absPath)
		}
	}
	p.docMu.RUnlock()
	for _, absPath := range paths {
		content := p.sourceCache[absPath]
		if err := p.enrichOpenDoc(client, absPath, content); err != nil {
			return err
		}
		p.docMu.Lock()
		p.openDocs[absPath] = true
		p.docVersions[absPath] = 1
		p.docMu.Unlock()
	}
	return nil
}
