package lspprovider

import (
	"strings"
	"sync"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspclient"
	"go.uber.org/zap"
)

// enrichPhaseHover 执行悬停阶段：为 enrichable 节点补充 semantic_type 元数据。
// 按文件分组并发处理，每个文件通过 AcquireDoc/ReleaseDoc 管理文档生命周期，文件内符号共享悬停并发池。
func (p *Provider) enrichPhaseHover(g memstore.Store, absRoot string, metrics *enrichMetrics) {
	// 筛选可增强且语言匹配的节点
	var nodes []*basetypes.Node
	for _, n := range g.AllNodes() {
		if isEnrichableNode(n) && p.languageMatches(n.Language) {
			nodes = append(nodes, n)
		}
	}
	fileList := collectFileTargets(nodes)
	if len(fileList) == 0 {
		return
	}

	fileSem := make(chan struct{}, p.maxParallel)
	hoverSem := make(chan struct{}, p.maxParallel)
	var wg sync.WaitGroup

	var diagMu sync.Mutex
	var firstHoverValue, firstHoverError, firstNodeName, firstNodeFile string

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
					col := identifierColumn(src, n.StartLine, n.Name)

					params := lspclient.HoverParams{
						TextDocumentPositionParams: lspclient.TextDocumentPositionParams{
							TextDocument: lspclient.TextDocumentIdentifier{URI: handle.URI},
							Position:     lspclient.Position{Line: n.StartLine - 1, Character: col},
						},
					}
					var hoverResult lspclient.HoverResult
					err := p.request(absRoot, "textDocument/hover", params, &hoverResult)
					if err != nil {
						metrics.hoverErr++
						diagMu.Lock()
						if firstHoverError == "" {
							firstHoverError = err.Error()
							firstNodeName = n.Name
							firstNodeFile = n.FilePath
						}
						diagMu.Unlock()
						return
					}
					metrics.hoverOK++

					typeInfo := extractTypeFromHover(hoverResult.Contents.Value)
					diagMu.Lock()
					if firstHoverValue == "" {
						firstHoverValue = hoverResult.Contents.Value
						if len(firstHoverValue) > 200 {
							firstHoverValue = firstHoverValue[:200]
						}
					}
					diagMu.Unlock()
					if typeInfo == "" {
						metrics.typeEmpty++
						return
					}
					enrich.EnrichNodeMeta(n, "semantic_type", typeInfo, p.Name())
					metrics.enriched++
				}(n)
			}
			nodeWg.Wait()
		}(ft)
	}
	wg.Wait()

	if p.logger != nil {
		p.logger.Info("LSP enrich: hover phase complete",
			zap.Int("hover_ok", metrics.hoverOK),
			zap.Int("hover_err", metrics.hoverErr),
			zap.Int("type_empty", metrics.typeEmpty),
			zap.Int("enriched", metrics.enriched),
			zap.String("first_hover_value", firstHoverValue),
			zap.String("first_hover_error", firstHoverError),
			zap.String("first_node_name", firstNodeName),
			zap.String("first_node_file", firstNodeFile),
		)
	}
}

// extractTypeFromHover 从 LSP 悬停返回的 markdown 文本中提取纯净类型签名。
func extractTypeFromHover(hover string) string {
	hover = strings.TrimPrefix(hover, "```go\n")
	hover = strings.TrimPrefix(hover, "```java\n")
	hover = strings.TrimPrefix(hover, "```\n")
	hover = strings.TrimSuffix(hover, "\n```")
	hover = strings.TrimSpace(hover)
	lines := strings.SplitN(hover, "\n", 2)
	if len(lines) > 0 {
		line := strings.TrimSpace(lines[0])
		if strings.HasPrefix(line, "func ") ||
			strings.HasPrefix(line, "type ") ||
			strings.HasPrefix(line, "var ") ||
			strings.HasPrefix(line, "const ") ||
			strings.HasPrefix(line, "field ") ||
			strings.HasPrefix(line, "package ") {
			return line
		}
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
		if !strings.Contains(line, " ") && len(line) > 0 && len(line) < 100 {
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
