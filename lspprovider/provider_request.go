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
	return p.requestWithParams(repoRoot, method, func() (any, error) { return params, nil }, result)
}

// requestWithParams rebuilds position-bearing params after reconnect so they use the new session's negotiated encoding.
func (p *Provider) requestWithParams(repoRoot, method string, buildParams func() (any, error), result any) error {
	if err := p.ensureClient(repoRoot); err != nil {
		return err
	}
	client := p.Client()
	if client == nil {
		return errProviderClosed
	}
	params, err := buildParams()
	if err != nil {
		return err
	}
	err = client.Call(method, params, result)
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
	params, err = buildParams()
	if err != nil {
		return err
	}
	return p.Client().Call(method, params, result)
}

func (p *Provider) requestAtDocumentPosition(doc *DocHandle, method string, line, sourceColumn int, build func(lspclient.Position) any, result any) error {
	return p.requestWithParams(doc.RepoRoot, method, func() (any, error) {
		position, err := p.lspPositionForDoc(doc, line, sourceColumn)
		if err != nil {
			return nil, err
		}
		return build(position), nil
	}, result)
}

// Definition 查询指定位置的定义位置，返回 LSP Location 列表。
// 该方法是独立对外接口，不依赖 Enrich 各阶段流水线。
func (p *Provider) Definition(repoRoot, relPath string, line, column int) ([]lspclient.Location, error) {
	var rawResult any
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		return p.requestAtDocumentPosition(doc, "textDocument/definition", line, column, func(position lspclient.Position) any {
			return lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}
		}, &rawResult)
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
		return p.requestAtDocumentPosition(doc, "textDocument/references", line, column, func(position lspclient.Position) any {
			return lspclient.ReferenceParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}, Context: lspclient.ReferenceContext{IncludeDeclaration: includeDeclaration}}
		}, &locations)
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
		return p.requestAtDocumentPosition(doc, "textDocument/implementation", line, column, func(position lspclient.Position) any {
			return lspclient.ImplementationParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}}
		}, &locations)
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
		return p.requestAtDocumentPosition(doc, "textDocument/hover", line, column, func(position lspclient.Position) any {
			return lspclient.HoverParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}}
		}, &result)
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
		return p.requestAtDocumentPosition(doc, "textDocument/prepareCallHierarchy", line, column, func(position lspclient.Position) any {
			return lspclient.CallHierarchyPrepareParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}}
		}, &items)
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
		return p.requestAtDocumentPosition(doc, "textDocument/prepareTypeHierarchy", line, column, func(position lspclient.Position) any {
			return lspclient.TypeHierarchyPrepareParams{TextDocumentPositionParams: lspclient.TextDocumentPositionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Position: position}}
		}, &items)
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
