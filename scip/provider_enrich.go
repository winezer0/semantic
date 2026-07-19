package scip

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/scipclient"
	"github.com/winezer0/semantic/scipstrategy"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/symbolmap"
	"go.uber.org/zap"
)

// Enrich 全量处理仓库：执行SCIP索引生成、解析索引文件、将语义数据写入代码图存储
func (p *Provider) Enrich(g memstore.Store, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()

	indexFile, err := p.runIndexer(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("scip indexer failed: %w", err)
	}
	defer func() { _ = os.Remove(indexFile) }()

	index, err := scipclient.ParseSCIPFile(indexFile)
	if err != nil {
		return nil, fmt.Errorf("scip parse failed: %w", err)
	}

	result := p.enrichFromIndex(g, index, repoRoot)
	result.Provider = p.Name()
	result.Language = p.languages[0]
	result.DurationMs = time.Since(start).Milliseconds()

	return result, nil
}

// EnrichFile 单文件增量语义增强（当前SCIP不支持高效增量索引）
func (p *Provider) EnrichFile(g memstore.Store, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	return nil, nil
}

// runIndexer 执行SCIP索引命令，生成index.scip临时文件，返回临时文件完整路径
func (p *Provider) runIndexer(repoRoot string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "gortex-scip-*")
	if err != nil {
		return "", err
	}

	outputPath := filepath.Join(tmpDir, "index.scip")

	args := make([]string, len(p.args))
	copy(args, p.args)
	args = append(args, "--output", outputPath)

	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.command, args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "SCIP_OUTPUT="+outputPath)

	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s timed out after %s: %w\noutput: %s", p.command, p.timeout, ctx.Err(), string(output))
		}
		return "", fmt.Errorf("%s failed: %w\noutput: %s", p.command, err, string(output))
	}

	if _, err := os.Stat(outputPath); os.IsNotExist(err) {
		alternatives := []string{
			filepath.Join(repoRoot, "index.scip"),
			filepath.Join(repoRoot, "dump.scip"),
		}
		for _, alt := range alternatives {
			if _, err := os.Stat(alt); err == nil {
				data, err := os.ReadFile(alt)
				if err == nil {
					_ = os.WriteFile(outputPath, data, 0644)
					_ = os.Remove(alt)
					return outputPath, nil
				}
			}
		}
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("scip output not found at %s", outputPath)
	}

	return outputPath, nil
}

// enrichFromIndex 将 SCIP 数据映射到 Gortex 图。
// 四阶段流水线：符号映射 → 引用边 → 接口实现 → 类型元数据。
func (p *Provider) enrichFromIndex(g memstore.Store, index *scipclient.SCIPIndex, repoRoot string) *semtypes.EnrichResult {
	result := &semtypes.EnrichResult{}
	symMap := symbolmap.NewSymbolMap()
	scipPathPrefix := computeSCIPPathPrefix(repoRoot)
	// 解析策略层：根据索引器名和语言选择对应策略
	// Provider.Name() 返回格式如 "scip-go"，可用作索引器名
	indexerName := p.Name()
	lang := p.languages[0]
	st := scipstrategy.Resolve(indexerName, lang)

	// 阶段1：遍历所有定义符号（内部 + 外部），构建【SCIP符号标识 → 图节点ID】映射表
	for _, doc := range index.Documents {
		relPath := normalizeSCIPPath(doc.RelativePath, scipPathPrefix)
		if relPath == "" {
			continue
		}
		for _, occ := range doc.Occurrences {
			if !occ.IsDefinition() {
				continue
			}
			line := occ.StartLine()
			expectedKinds := st.ExpectedDefinitionKinds(occ.Symbol)
			node := enrich.MatchNodeByFileLineAndKinds(g, relPath, line, expectedKinds)
			if node == nil {
				symName := st.ExtractSymbolName(occ.Symbol)
				if symName != "" {
					node = matchNodeByNameAndKinds(g, symName, relPath, expectedKinds)
				}
			}
			if node != nil {
				symMap.Add(occ.Symbol, node.ID)
				result.SymbolsCovered++
			}
		}
	}
	for _, ext := range index.ExternalSymbols {
		extResult := ensureExternalNodeWithStats(g, ext.Symbol, p.languages[0], p.Name())
		if extResult.nodeID != "" {
			symMap.Add(ext.Symbol, extResult.nodeID)
			result.SymbolsCovered++
			if extResult.moduleEdgeAdded {
				result.EdgesAdded++
			}
		}
	}

	for _, n := range g.AllNodes() {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
			continue
		}
		for _, lang := range p.languages {
			if n.Language == lang {
				result.SymbolsTotal++
				break
			}
		}
	}
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}

	if p.definitionsOnly {
		if p.logger != nil {
			p.logger.Debug("scip: definitions-only fast path; skipping reference pass",
				zap.Int("symbols_covered", result.SymbolsCovered))
		}
		return result
	}

	// 阶段2：处理所有符号引用，生成/确认代码引用关系边
	for _, doc := range index.Documents {
		relPath := normalizeSCIPPath(doc.RelativePath, scipPathPrefix)
		if relPath == "" {
			continue
		}
		for _, occ := range doc.Occurrences {
			// 跳过纯定义位点：只有 Definition 角色，没有 Call/Reference/Implementation 角色。
			// SCIP 中定义和引用可以共存于同一个 occurrence（如方法调用位点同时是 Definition），
			// 因此需要保留那些同时具有 Call/Reference/Implementation 角色的定义位点。
			// 例如：scip-go 对 fmt.Println 的 occurrence 可能标记为 Definition+Declaration，
			// 如果不加 !occ.IsCall() 判断，这类外部调用会被错误跳过。
			if occ.IsDefinition() && !occ.IsCall() && !occ.IsReference() && !occ.IsImplementation() {
				continue
			}

			refLine := occ.StartLine()
			refNode := findContainingNode(g, relPath, refLine)
			if refNode == nil {
				continue
			}
			defNodeID, ok := symMap.GortexID(occ.Symbol)
			if !ok {
				// 符号不在映射表中，检查是否像外部符号（scip-go 格式）
				// 外部符号格式：scip-go gomod <module> <version> <package>/<symbol>(). 或 <package>/
				if strings.HasPrefix(occ.Symbol, "scip-go ") {
					// 调用 ensureExternalNodeWithStats 创建/获取外部节点
					extResult := ensureExternalNodeWithStats(g, occ.Symbol, p.languages[0], p.Name())
					if extResult.nodeID != "" {
						symMap.Add(occ.Symbol, extResult.nodeID)
						defNodeID = extResult.nodeID
						ok = true
						if extResult.moduleEdgeAdded {
							result.EdgesAdded++
						}
					}
				}
				if !ok {
					continue
				}
			}
			if existing := claimSCIPEdge(g, refNode.ID, defNodeID, refLine, p.Name()); existing != nil {
				result.EdgesConfirmed++
				continue
			}
			// 通过策略层根据 SCIP SymbolRoles 和符号特征推断边类型
			targetNode := g.GetNode(defNodeID)
			targetKind := basetypes.KindFunction
			if targetNode != nil {
				targetKind = targetNode.Kind
			}
			kind := st.InferEdgeKind(occ.Symbol, occ.SymbolRoles, targetKind)
			if kind == "" {
				continue
			}
			// 避免重复新增相同类型的边
			if enrich.FindMatchingEdge(g, refNode.ID, defNodeID, kind) != nil {
				continue
			}
			enrich.AddSemanticEdge(g, refNode.ID, defNodeID, kind, relPath, refLine, p.Name())
			result.EdgesAdded++
		}
	}

	// 阶段3：处理SCIP中的接口实现关系，生成 implements 实现边
	// 遍历内部符号 + 外部符号的 relationship
	processRelationships := func(symbol string, rels []scipclient.SCIPRelationship) {
		for _, rel := range rels {
			if !rel.IsImplementation {
				continue
			}
			implID, ok := symMap.GortexID(symbol)
			if !ok {
				continue
			}
			ifaceID, ok := symMap.GortexID(rel.Symbol)
			if !ok {
				continue
			}
			existing := enrich.FindMatchingEdge(g, implID, ifaceID, basetypes.EdgeImplements)
			if existing != nil {
				if existing.Confidence < 1.0 {
					enrich.ConfirmEdgeInStore(g, existing, p.Name())
					result.EdgesConfirmed++
				}
				continue
			}
			implNode := g.GetNode(implID)
			if implNode == nil {
				continue
			}
			enrich.AddSemanticEdge(g, implID, ifaceID, basetypes.EdgeImplements,
				implNode.FilePath, implNode.StartLine, p.Name())
			result.EdgesAdded++
		}
	}
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			processRelationships(sym.Symbol, sym.Relationships)
		}
	}
	for _, ext := range index.ExternalSymbols {
		processRelationships(ext.Symbol, ext.Relationships)
	}

	p.detectImplementsFallback(g, result)

	// 阶段4：从SCIP符号注释中提取类型信息，补充节点元数据
	// 统一收集修改后的节点，最后批量写入存储
	var stampedNodes []*basetypes.Node
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			nodeID, ok := symMap.GortexID(sym.Symbol)
			if !ok {
				continue
			}
			node := g.GetNode(nodeID)
			if node == nil {
				continue
			}
			if len(sym.Documentation) > 0 {
				typeInfo := extractTypeFromDocs(sym.Documentation)
				if typeInfo != "" {
					enrich.EnrichNodeMeta(node, basetypes.MetaSemanticType, typeInfo, p.Name())
					result.NodesEnriched++
					stampedNodes = append(stampedNodes, node)
				}
			}
		}
	}
	if len(stampedNodes) > 0 {
		g.AddBatch(stampedNodes, nil)
	}

	return result
}

// detectImplementsFallback 通过分析图中类型节点的方法签名,补充 SCIP 未能提供的 implements 边。
// SCIP 索引可能不包含完整的接口实现关系,此作为兜底机制检测未显示的实现关系。
func (p *Provider) detectImplementsFallback(g memstore.Store, result *semtypes.EnrichResult) {
	// 收集所有接口及其方法签名
	interfaceMethods := make(map[string][]string)
	for _, n := range g.AllNodes() {
		if n.Kind != basetypes.KindInterface {
			continue
		}
		methods := extractInterfaceMethods(n)
		if len(methods) > 0 {
			interfaceMethods[n.ID] = methods
		}
	}
	if len(interfaceMethods) == 0 {
		return
	}

	// 收集类型已实现的方法
	typeMethods := make(map[string][]string)
	for _, n := range g.AllNodes() {
		if n.Kind != basetypes.KindType {
			continue
		}
		methods, _ := n.Meta[basetypes.MetaMethods].([]any)
		for _, m := range methods {
			if ms, ok := m.(string); ok {
				typeMethods[n.ID] = append(typeMethods[n.ID], ms)
			}
		}
	}

	// 检测实现关系:类型方法覆盖接口所有方法
	for ifaceID, ifaceMethods := range interfaceMethods {
		for typeID, tMethods := range typeMethods {
			if implementsAll(tMethods, ifaceMethods) {
				if existing := enrich.FindMatchingEdge(g, typeID, ifaceID, basetypes.EdgeImplements); existing == nil {
					node := g.GetNode(typeID)
					if node != nil {
						enrich.AddSemanticEdge(g, typeID, ifaceID, basetypes.EdgeImplements, node.FilePath, node.StartLine, p.Name())
						result.EdgesAdded++
					}
				}
			}
		}
	}
}

// extractInterfaceMethods 从接口节点的 methods 元数据中提取方法签名列表。
func extractInterfaceMethods(n *basetypes.Node) []string {
	if n.Meta == nil {
		return nil
	}
	methods, _ := n.Meta[basetypes.MetaMethods].([]any)
	var result []string
	for _, m := range methods {
		if ms, ok := m.(string); ok {
			result = append(result, ms)
		}
	}
	return result
}

// implementsAll 检查 typeMethods 是否包含 interfaceMethods 中的所有方法。
func implementsAll(typeMethods, ifaceMethods []string) bool {
	if len(typeMethods) < len(ifaceMethods) {
		return false
	}
	methodSet := make(map[string]bool, len(typeMethods))
	for _, m := range typeMethods {
		methodSet[m] = true
	}
	for _, m := range ifaceMethods {
		if !methodSet[m] {
			return false
		}
	}
	return true
}
