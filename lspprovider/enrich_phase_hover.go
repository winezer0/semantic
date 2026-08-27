package lspprovider

import (
	"context"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspclient"
	"log/slog"
	"strings"
	"sync"
)

// enrichPhaseHover 执行悬停阶段：为 enrichable 节点补充 semantic_type 元数据。
// 按文件分组并发处理，每个文件通过 AcquireDoc/ReleaseDoc 管理文档生命周期，文件内符号共享悬停并发池。
func (p *Provider) enrichPhaseHover(ctx context.Context, g memstore.ContextStore, absRoot string, metrics *enrichMetrics) error {
	// 筛选可增强且语言匹配的节点
	var nodes []*basetypes.Node
	nodesAll, err := g.AllNodesContext(ctx)
	if err != nil {
		return fmt.Errorf("read hover nodes: %w", err)
	}
	for _, n := range nodesAll {
		if isEnrichableNode(n) && p.languageMatches(n.Language) {
			nodes = append(nodes, n)
		}
	}
	fileList := collectFileTargets(nodes)
	if len(fileList) == 0 {
		return nil
	}
	fileSem := make(chan struct{}, p.maxParallel)
	hoverSem := make(chan struct{}, p.maxParallel)
	var wg sync.WaitGroup
	var diagMu sync.Mutex
	var firstHoverValue, firstHoverError, firstNodeName, firstNodeFile string
	stampedNodes := make([]*basetypes.Node, 0, len(nodes))
	for _, ft := range fileList {
		wg.Add(1)
		fileSem <- struct{}{}
		go func(ft *fileTargets) {
			defer func() { <-fileSem; wg.Done() }()
			handle, err := p.AcquireDoc(absRoot, ft.rel)
			if err != nil {
				return
			}
			defer func() { _ = p.ReleaseDoc(handle) }()
			var nodeWg sync.WaitGroup
			for _, n := range ft.nodes {
				nodeWg.Add(1)
				hoverSem <- struct{}{}
				go func(n *basetypes.Node) {
					defer func() { <-hoverSem; nodeWg.Done() }()
					src := p.GetSource(absRoot, n.FilePath)
					col := identifierColumn(src, n.StartLine, n.Name, n.StartCol)
					params := lspclient.HoverParams{
						TextDocumentPositionParams: lspclient.TextDocumentPositionParams{
							TextDocument: lspclient.TextDocumentIdentifier{URI: handle.URI},
							Position:     lspclient.Position{Line: n.StartLine - 1, Character: col},
						},
					}
					var hoverResult lspclient.HoverResult
					err := p.request(absRoot, "textDocument/hover", params, &hoverResult)
					if err != nil {
						diagMu.Lock()
						metrics.hoverErr++
						if firstHoverError == "" {
							firstHoverError = err.Error()
							firstNodeName = n.Name
							firstNodeFile = n.FilePath
						}
						diagMu.Unlock()
						return
					}
					typeInfo := extractTypeFromHover(hoverResult.Contents.Value)
					diagMu.Lock()
					metrics.hoverOK++
					if firstHoverValue == "" {
						firstHoverValue = hoverResult.Contents.Value
						if len(firstHoverValue) > 200 {
							firstHoverValue = firstHoverValue[:200]
						}
					}
					diagMu.Unlock()
					if typeInfo == "" {
						diagMu.Lock()
						metrics.typeEmpty++
						diagMu.Unlock()
						return
					}
					enrich.EnrichNodeMeta(n, basetypes.MetaSemanticType, typeInfo, p.Name())
					diagMu.Lock()
					metrics.enriched++
					stampedNodes = append(stampedNodes, n)
					diagMu.Unlock()
				}(n)
			}
			nodeWg.Wait()
		}(ft)
	}
	wg.Wait()
	if len(stampedNodes) > 0 {
		if err := g.AddBatchContext(ctx, stampedNodes, nil); err != nil {
			return fmt.Errorf("persist hover metadata: %w", err)
		}
	}
	if p.logger != nil {
		p.logger.InfoContext(ctx, "LSP enrich: hover phase complete",
			slog.Int("hover_ok", metrics.hoverOK),
			slog.Int("hover_err", metrics.hoverErr),
			slog.Int("type_empty", metrics.typeEmpty),
			slog.Int("enriched", metrics.enriched),
			slog.String("first_hover_value", firstHoverValue),
			slog.String("first_hover_error", firstHoverError),
			slog.String("first_node_name", firstNodeName),
			slog.String("first_node_file", firstNodeFile),
		)
	}
	return nil
}

// extractTypeFromHover 从 LSP 悬停返回的 markdown 文本中提取纯净类型签名。
// 支持所有语言的 markdown 围栏格式（```go、```cpp、```typescript、```rust 等）以及纯文本格式。
func extractTypeFromHover(hover string) string {
	hover = strings.TrimSpace(hover)
	// 通用围栏剥离：匹配任意语言标签（```go、```cpp、```typescript、```rust 等）或无标签裸围栏
	if strings.HasPrefix(hover, "```") {
		if idx := strings.IndexByte(hover, '\n'); idx >= 0 {
			hover = hover[idx+1:]
		}
		hover = strings.TrimSuffix(hover, "```")
		hover = strings.TrimSpace(hover)
	}
	lines := strings.SplitN(hover, "\n", 2)
	if len(lines) > 0 {
		line := strings.TrimSpace(lines[0])
		// Go 风格关键字
		if strings.HasPrefix(line, "func ") ||
			strings.HasPrefix(line, "type ") ||
			strings.HasPrefix(line, "var ") ||
			strings.HasPrefix(line, "const ") ||
			strings.HasPrefix(line, "field ") ||
			strings.HasPrefix(line, "package ") {
			return line
		}
		// Java / Kotlin / C# / PHP 风格关键字
		if strings.HasPrefix(line, "public ") ||
			strings.HasPrefix(line, "private ") ||
			strings.HasPrefix(line, "protected ") ||
			strings.HasPrefix(line, "abstract ") ||
			strings.HasPrefix(line, "static ") ||
			strings.HasPrefix(line, "final ") ||
			strings.HasPrefix(line, "class ") ||
			strings.HasPrefix(line, "interface ") ||
			strings.HasPrefix(line, "enum ") ||
			strings.HasPrefix(line, "void ") ||
			strings.HasPrefix(line, "@") {
			return line
		}
		// C / C++ / Rust / Python / TypeScript 等：无显式访问修饰符的函数签名
		// 直接返回非空单行内容（如 `std::string run(...)` 或 `(cmd: str) -> str`）
		if len(line) > 0 && len(line) < 200 {
			return line
		}
	}
	return ""
}

// languageMatches 判断目标语言是否属于当前 Provider 支持的语言列表。
func (p *Provider) languageMatches(lang string) bool {
	if lang == "" {
		return true
	}
	for _, l := range p.languages {
		if l == lang {
			return true
		}
	}
	return false
}
