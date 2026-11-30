package lspprovider

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/winezer0/semantic/lspclient"
	"path/filepath"
)

// request retries a disconnected session only after its resources are reclaimed.
func (p *Provider) request(repoRoot, method string, params any, result any) error {
	if err := p.ensureClient(repoRoot); err != nil {
		return err
	}
	client := p.Client()
	if client == nil {
		return errProviderClosed
	}
	err := client.Call(method, params, result)
	if !isServerExitError(err) {
		return err
	}
	p.reconnectMu.Lock()
	defer p.reconnectMu.Unlock()
	p.reconnectCount.Add(1)
	if cleanupErr := p.resetForReconnect(); cleanupErr != nil {
		return errors.Join(err, cleanupErr)
	}
	if err := p.ensureClientLocked(repoRoot); err != nil {
		return err
	}
	// After reconnect, ensure the document needed by this request is fully reopened
	// before retrying, to avoid "document not open" errors from the LSP server.
	if p.reconnectDocPath != "" {
		p.docMu.RLock()
		content, hasContent := p.sourceCache[p.reconnectDocPath]
		p.docMu.RUnlock()
		if hasContent {
			_ = p.enrichOpenDoc(p.Client(), p.reconnectDocPath, content)
		}
	}
	return p.Client().Call(method, params, result)
}

// Definition 查询指定位置的定义位置，返回 LSP Location 列表。
// 该方法是独立对外接口，不依赖 Enrich 各阶段流水线。
func (p *Provider) Definition(repoRoot, relPath string, line, column int) ([]lspclient.Location, error) {
	var rawResult any
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}
		return p.request(doc.RepoRoot, "textDocument/definition", params, &rawResult)
	})
	if err != nil {
		return nil, err
	}
	if rawResult == nil {
		return nil, nil
	}
	// LSP 规范允许返回 Location | Location[] | LocationLink[] | null
	// 这里我们尝试将 rawResult 转换为 []lspclient.Location
	// 由于 json.Unmarshal 已经将 rawResult 解析为 map[string]any 或 []any，
	// 我们需要重新序列化再反序列化，或者使用类型断言。
	// 最简单的方法是使用 json.Marshal 和 json.Unmarshal
	// 先尝试解析为数组
	var locations []lspclient.Location
	rawBytes, err := json.Marshal(rawResult)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawBytes, &locations); err == nil {
		return locations, nil
	}
	// 如果解析为数组失败，尝试解析为单个 Location
	var singleLocation lspclient.Location
	if err := json.Unmarshal(rawBytes, &singleLocation); err == nil {
		return []lspclient.Location{singleLocation}, nil
	}
	return nil, fmt.Errorf("unexpected definition result type")
}

// FindReferences 查询指定位置的引用位置。
func (p *Provider) FindReferences(repoRoot, relPath string, line, column int, includeDeclaration bool) ([]lspclient.Location, error) {
	var locations []lspclient.Location
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.ReferenceParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}, Context: lspclient.ReferenceContext{IncludeDeclaration: includeDeclaration}}
		return p.request(doc.RepoRoot, "textDocument/references", params, &locations)
	})
	if err != nil {
		return nil, err
	}
	return locations, nil
}

// FindImplementations 查询指定位置的实现位置。
func (p *Provider) FindImplementations(repoRoot, relPath string, line, column int) ([]lspclient.Location, error) {
	var locations []lspclient.Location
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.ImplementationParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}}
		return p.request(doc.RepoRoot, "textDocument/implementation", params, &locations)
	})
	if err != nil {
		return nil, err
	}
	return locations, nil
}

// Hover 查询指定位置的悬停信息。
func (p *Provider) Hover(repoRoot, relPath string, line, column int) (*lspclient.HoverResult, error) {
	var result lspclient.HoverResult
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.HoverParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}}
		return p.request(doc.RepoRoot, "textDocument/hover", params, &result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// PrepareCallHierarchy 查询指定位置的调用层级根节点。
func (p *Provider) PrepareCallHierarchy(repoRoot, relPath string, line, column int) ([]lspclient.CallHierarchyItem, error) {
	var items []lspclient.CallHierarchyItem
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.CallHierarchyPrepareParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}}
		return p.request(doc.RepoRoot, "textDocument/prepareCallHierarchy", params, &items)
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// PrepareTypeHierarchy 查询指定位置的类型层级根节点。
func (p *Provider) PrepareTypeHierarchy(repoRoot, relPath string, line, column int) ([]lspclient.TypeHierarchyItem, error) {
	var items []lspclient.TypeHierarchyItem
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.TypeHierarchyPrepareParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: lspclient.Position{Line: line, Character: lspCharacterFromSourceColumn(column)}}}
		return p.request(doc.RepoRoot, "textDocument/prepareTypeHierarchy", params, &items)
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// joinPath 生成仓库内文件的绝对路径。
func joinPath(repoRoot, relPath string) string {
	return filepath.Join(repoRoot, relPath)
}
