package scip

import (
	"fmt"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/langmeta/stdlib"
	"github.com/winezer0/parser/memstore"
)

// parseSCIPExternalSymbol 解析 SCIP 外部符号标识，提取包路径和符号名称。
//
// SCIP 符号格式：scip-<tool> <manager> <package> <version> <path>
//
//	Go:     scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo().
//	Python: scip-python pypi requests 2.31.0 requests.Session.send().
//	TS:     scip-typescript npm lodash 4.17.0 _.debounce().
//
// 包路径提取规则：
//   - Go: 使用模块路径（github.com/foo/bar），因为 Go 的包路径 = 模块路径 + 子目录
//   - 其他语言：使用 package name（requests, lodash 等），因为包名构成唯一标识
//
// 符号名提取：复用 extractSymbolName 逻辑。
func parseSCIPExternalSymbol(symbol string) (pkgPath, symName string) {
	parts := strings.Fields(symbol)
	if len(parts) < 5 {
		return "", ""
	}
	// parts[0] = scip-<tool> (如 "scip-go")
	// parts[1] = manager (如 "gomod", "pypi", "npm")
	// parts[2] = package (如 "github.com/foo/bar", "requests", "lodash")
	// parts[3] = version (如 "v1.0.0", "2.31.0")
	// parts[4:] = scoped package + symbol path
	tool := parts[0]

	// Go 模块路径可能包含 /, 但 SCIP 格式中空格分隔字段。
	// 对于 Go: "scip-go gomod github.com/foo/bar v1.0.0 pkg.Foo()."
	// 包路径 = "github.com/foo/bar"（位于 parts[2]）
	if strings.HasPrefix(tool, "scip-go") {
		pkgPath = parts[2]
	} else {
		// 其他语言：包管理器命名空间的包名即为标识
		pkgPath = parts[2]
	}

	// 符号名：最后一段（parts[len(parts)-1]），复用 extractSymbolName
	if len(parts) > 4 {
		symName = extractSymbolName(symbol)
	}
	return pkgPath, symName
}

// extractModuleFromSCIPSymbol 从 SCIP 符号中提取模块路径/名称。
// 与 parseSCIPExternalSymbol 类似，但返回的是模块级标识（不含符号名）。
//
// 对于 Go 模块：返回完整的模块路径（如 "github.com/foo/bar"）
// 对于 PyPI/npm 包：返回包名（如 "requests"）
func extractModuleFromSCIPSymbol(symbol string) string {
	parts := strings.Fields(symbol)
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// externalNodeID 构造外部符号的标准化图节点 ID，使用 ToNode 统一编码格式。
// ?????????????? ToNode ???? ID????????????
func externalNodeID(lang, pkgPath, symName string, kind basetypes.NodeKind) string {
	if pkgPath == "" || symName == "" {
		return ""
	}
	return basetypes.ToNode{
		NodeKind:   kind,
		Name:       symName,
		FilePath:   "",
		PkgName:    pkgPath,
		Language:   lang,
		IsResolved: true,
	}.ToNodeID()
}

// moduleNodeID 构造模块节点的标准化图节点 ID。
// 委托到 basetypes.MakeEcoModuleNodeID，使用 ToNode 统一编码格式
func moduleNodeID(lang, modulePath string) string {
	return basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName(modulePath),
		PkgName:    modulePath,
		Language:   lang,
		Version:    "",
		IsResolved: true,
	}.ToNodeID()
}

// sharedStdlibModuleID 返回标准库共享模块节点的标准化 ID。
// 委托到 basetypes.MakeEcoModuleNodeID，使用 ToNode 统一编码格式
func sharedStdlibModuleID(lang string) string {
	return basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ModulePathStdlib,
		PkgName:    basetypes.ModulePathStdlib,
		Language:   lang,
		Version:    "",
		IsResolved: true,
	}.ToNodeID()
}

// kindForExternalSymbol 从 SCIP 外部符号的 path 部分推断其图节点类型。
//
// 推断规则：
//   - 符号路径含 "()." → KindFunction（函数/方法调用）
//   - 符号路径含 "#" → KindType（类型属性/字段）
//   - 其余 → 默认为 KindFunction
//
// 注：SCIP 协议不提供完整的类型系统，此推断为最佳猜测。
func kindForExternalSymbol(symName, fullSymbol string) basetypes.NodeKind {
	// 取符号路径部分：SCIP 完整标识以空格分隔，最后一段为符号路径。
	parts := strings.Fields(fullSymbol)
	path := fullSymbol
	if len(parts) > 0 {
		path = parts[len(parts)-1]
	}
	if strings.Contains(path, "().") {
		return basetypes.KindFunction
	}
	if strings.Contains(path, "#") {
		return basetypes.KindType
	}
	return basetypes.KindFunction
}

// ensureExternalNode 为 SCIP 外部符号创建或获取图节点。
// 遵循 SCIP 数据原则：只创建 ExternalSymbols 中确实存在的节点。
//
// 每次创建外部节点时同步创建其归属模块节点和 EdgeDependsOnModule 边。
// 返回外部节点的图 ID。

type externalNodeResult struct {
	nodeID          string
	nodeAdded       bool
	moduleEdgeAdded bool
}

func ensureExternalNode(g memstore.Store, symbol, lang, provider string) string {
	return ensureExternalNodeWithStats(g, symbol, lang, provider).nodeID
}

// ensureExternalNodeWithStats 为 SCIP 外部符号创建或获取图节点，并返回本次实际新增统计。
func ensureExternalNodeWithStats(g memstore.Store, symbol, lang, provider string) externalNodeResult {
	pkgPath, symName := parseSCIPExternalSymbol(symbol)
	if pkgPath == "" || symName == "" {
		return externalNodeResult{}
	}

	// 创建外部符号节点
	kind := kindForExternalSymbol(symName, symbol)
	nodeID := externalNodeID(lang, pkgPath, symName, kind)
	if nodeID == "" {
		return externalNodeResult{}
	}
	result := externalNodeResult{nodeID: nodeID}

	if existing := g.GetNode(nodeID); existing != nil {
		return result
	}
	source := externalSource(lang, pkgPath)
	g.AddNode(&basetypes.Node{
		ID:       nodeID,
		Kind:     kind,
		Name:     symName,
		FilePath: externalFilePath(lang, pkgPath),
		Language: lang,
		Source:   source,
		Meta: map[string]any{
			basetypes.MetaSCIPSymbol:     symbol,
			basetypes.MetaSemanticSource: provider,
		},
	})
	result.nodeAdded = true

	// 创建外部符号节点 + EdgeDependsOnModule ?
	modulePath := extractModuleFromSCIPSymbol(symbol)
	moduleID := ensureModuleNode(g, modulePath, lang, provider)
	if moduleID == "" || hasEdge(g, nodeID, moduleID, basetypes.EdgeDependsOnModule) {
		return result
	}
	g.AddEdge(&basetypes.Edge{
		From:            nodeID,
		To:              moduleID,
		Kind:            basetypes.EdgeDependsOnModule,
		Source:          source,
		SourceFile:      externalFilePath(lang, pkgPath),
		Line:            0,
		Confidence:      1.0,
		ConfidenceLabel: basetypes.ConfLabelExtracted,
		Origin:          basetypes.OriginLSPResolved,
		Meta: map[string]any{
			basetypes.MetaSemanticSource: provider,
		},
	})
	result.moduleEdgeAdded = true
	return result
}

func hasEdge(g memstore.Store, from, to string, kind basetypes.EdgeKind) bool {
	for _, edge := range g.GetOutEdges(from) {
		if edge.To == to && edge.Kind == kind {
			return true
		}
	}
	return false
}

// ensureModuleNode 为模块路径创建或获取 KindModule 节点。
//
// 标准库包（如 Go 的 fmt、Python 的 os）会被路由到共享的 module::<lang>:stdlib
// 节点，避免每个 stdlib 包创建独立的模块节点。与 goanalysis 的 module::go:stdlib
// 处理方式保持一致。
func ensureModuleNode(g memstore.Store, modulePath, lang, provider string) string {
	if modulePath == "" {
		return ""
	}

	var moduleID string
	var nodeName string

	if stdlib.IsStdLib(lang, modulePath) {
		moduleID = sharedStdlibModuleID(lang)
		nodeName = modulePath
	} else {
		moduleID = moduleNodeID(lang, modulePath)
		nodeName = modulePath
	}

	if existing := g.GetNode(moduleID); existing != nil {
		return moduleID
	}

	g.AddNode(&basetypes.Node{
		ID:       moduleID,
		Kind:     basetypes.KindModule,
		Name:     nodeName,
		FilePath: externalFilePath(lang, modulePath),
		Language: lang,
		Source:   externalSource(lang, modulePath),
		Meta: map[string]any{
			basetypes.MetaEcosystem:      lang,
			basetypes.MetaPath:           modulePath,
			basetypes.MetaSemanticSource: provider,
		},
	})

	return moduleID
}

// externalSource 返回 SCIP 外部包的结构化来源。
func externalSource(lang, modulePath string) string {
	if stdlib.IsStdLib(lang, modulePath) {
		return basetypes.SourceStd
	}
	return basetypes.SourceDep
}

// externalFilePath 为外部符号/模块构建虚拟文件路径。
// 格式：ext::<lang>::<pkgPath>
func externalFilePath(lang, pkgPath string) string {
	if pkgPath == "" {
		return ""
	}
	return fmt.Sprintf("ext::%s::%s", lang, pkgPath)
}
