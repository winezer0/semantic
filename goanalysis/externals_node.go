package goanalysis

import (
	"go/types"

	"github.com/winezer0/parser/basetypes"
	"golang.org/x/tools/go/packages"
)

// externalNodeID 构造外部符号的标准图节点ID，使用 ToNode 统一编码格式。
// pkg 参数来自 go/packages，用于判断包类型：
//   - Module == nil → 标准库，使用 SourceStd（isComplete 条件更宽松，生成 NODE:: 前缀）
//   - 其他 → 外部模块缓存，使用 SourceImport（isComplete 需要源码坐标，生成 UNRS:: 前缀）
func externalNodeID(importPath string, obj types.Object, pkg *packages.Package) string {
	if obj == nil || importPath == "" {
		return ""
	}
	kind := externalNodeKind(obj)

	// 根据包类型选择 Source：标准库用 SourceStd，模块缓存用 SourceImport
	source := basetypes.SourceImport
	if pkg != nil && pkg.Module == nil {
		source = basetypes.SourceStd
	}

	tn := basetypes.ToNode{
		NodeKind:   kind,
		Name:       obj.Name(),
		PkgName:    importPath,
		Language:   basetypes.LanguageGo,
		Source:     source,
		IsResolved: true,
	}
	if kind == basetypes.KindMethod {
		if sig, ok := obj.Type().(*types.Signature); ok && sig.Recv() != nil {
			tn.TypeName = receiverTypeName(sig.Recv().Type())
			tn.Method = obj.Name()
			tn.Name = ""
		}
	}
	return tn.ToNodeID()
}

// externalNodeKind 将 types.Object 映射到 basetypes.NodeKind。
// 区分规则：
//   - TypeName 指向 types.Interface → KindInterface
//   - TypeName 指向其他类型 → KindType
//   - Func 带有接收者 → KindMethod
//   - Func 无接收者 → KindFunction
//   - Var → KindVariable
//   - Const → KindConstant
//   - 其他（含 local/ universe scope）→ 空字符串
func externalNodeKind(obj types.Object) basetypes.NodeKind {
	if obj == nil {
		return ""
	}
	switch t := obj.(type) {
	case *types.Func:
		sig := t.Type().(*types.Signature)
		if sig.Recv() != nil {
			return basetypes.KindMethod
		}
		return basetypes.KindFunction
	case *types.TypeName:
		if _, isIface := t.Type().Underlying().(*types.Interface); isIface {
			return basetypes.KindInterface
		}
		return basetypes.KindType
	case *types.Var:
		return basetypes.KindVariable
	case *types.Const:
		return basetypes.KindConstant
	}
	return ""
}

// externalFilePath 为外部符号构建其在模块缓存中的虚拟文件路径。
// 使用标准 ToNode 编码格式（Source: SourceImport）替代 ext:: 前缀拼接。
func externalFilePath(importPath string) string {
	if importPath == "" {
		return ""
	}
	return basetypes.ToNode{
		NodeKind: basetypes.KindFile,
		Name:     importPath,
		PkgName:  importPath,
		Source:   basetypes.SourceImport,
		Language: basetypes.LanguageGo,
	}.ToNodeID()
}

// buildExternalNode 创建外部符号节点，使用 types.Object 的元数据填充。
// 节点 Meta 中包含完整的外部符号可追溯信息：来源、包路径、模块种类、签名等。
// 这些 Meta 字段被 enrich 流程和测试断言依赖，不可随意移除。
func buildExternalNode(nodeID string, kind basetypes.NodeKind, importPath, moduleID string, pkg *packages.Package, obj types.Object, provider string) *basetypes.Node {
	meta := map[string]any{
		"is_external":     true,
		"module_kind":     classifyPackage(pkg),
		"import_path":     importPath,
		"semantic_source": provider,
	}
	if obj != nil {
		meta["stdimport"] = pkg.PkgPath
		meta["signature"] = obj.String()
	}

	// 方法绑定的接收者类型信息
	sig, isFunc := obj.Type().(*types.Signature)
	if isFunc && sig.Recv() != nil {
		recvName := receiverTypeName(sig.Recv().Type())
		if recvName != "" {
			meta[basetypes.MetaReceiver] = recvName
			meta["origin"] = "goanalysis" //TODO 由于删除了Origin字段，此处先存储到Meta中去
		}
	}

	return &basetypes.Node{
		ID:       nodeID,
		Kind:     kind,
		Name:     obj.Name(),
		FilePath: externalFilePath(importPath),
		Language: basetypes.LanguageGo,
		//Origin:   "goanalysis", //TODO 由于删除了Origin字段，此处不知道会怎么样
		Meta: meta,
	}
}

// classifyPackage 将 go/packages.Package 按其在项目中的角色分类。
// 返回值：module_cache（模块缓存依赖）、stdlib（标准库）、main（主模块自身）、unknown
//
// 分类规则：
//   - Module == nil → stdlib
//   - Module.Main == true → main
//   - 其他 → module_cache
func classifyPackage(pkg *packages.Package) string {
	if pkg == nil {
		return basetypes.ModuleKindUnknown
	}
	if pkg.Module == nil {
		return basetypes.ModuleKindStdlib
	}
	if pkg.Module.Main {
		return basetypes.ModuleKindMain
	}
	return basetypes.ModuleKindModuleCache
}

// modulePathOf 返回包 pkg 所属的 go.mod 模块标识路径。
// 标准库返回 "stdlib"；主模块返回模块路径；外部缓存返回去重后的模块路径。
func modulePathOf(pkg *packages.Package) string {
	if pkg == nil || pkg.Module == nil {
		return basetypes.ModulePathStdlib
	}
	mod := pkg.Module
	if mod.Replace != nil {
		mod = mod.Replace
	}
	return mod.Path
}

// receiverTypeName 从方法接收者类型中提取类型名称，剥离指针和包前缀。
func receiverTypeName(typ types.Type) string {
	t := typ
	for {
		p, ok := t.(*types.Pointer)
		if !ok {
			break
		}
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return ""
	}
	return named.Obj().Name()
}

// goModuleNodeID 返回 KindModule 的规范图节点ID。
// 委托到 basetypes.MakeEcoModuleNodeID，使用 ToNode 统一编码格式
func goModuleNodeID(path, version string) string {
	return basetypes.ToNode{
		NodeKind:   basetypes.KindModule,
		Name:       basetypes.ShortModuleName(path),
		PkgName:    path,
		Language:   basetypes.LanguageGo,
		Version:    version,
		Source:     basetypes.SourceImport,
		IsResolved: true,
	}.ToNodeID()
}

// shortModulePath 返回模块路径的最后有效分段。
// 移除 Go modules 的 /vN 大版本后缀，使 github.com/foo/bar/v2 返回 bar 而非 v2。
func shortModulePath(path string) string {
	return basetypes.ShortModuleName(path)
}

// isMajorVersion 判断字符串是否为 Go modules 大版本后缀（v2、v3 等）。
func isMajorVersion(s string) bool {
	return basetypes.IsMajorVersionSegment(s)
}

// ensureModuleNode 为包 pkg 创建 KindModule 节点，返回模块节点 ID。
// 标准库共享一个 module::go:stdlib 节点；模块缓存包创建独立节点；主模块包返回 ""。
func (e *externalsAttribution) ensureModuleNode(pkg *packages.Package) string {
	if pkg == nil {
		return ""
	}
	importPath := pkg.PkgPath
	if id, ok := e.moduleByPath[importPath]; ok {
		return id
	}

	if pkg.Module == nil {
		if !e.stdlibCreated {
			if existing := e.g.GetNode(stdlibModuleID); existing == nil {
				e.g.AddNode(&basetypes.Node{
					ID:       stdlibModuleID,
					Kind:     basetypes.KindModule,
					Name:     basetypes.ModulePathStdlib,
					FilePath: externalFilePath(basetypes.ModulePathStdlib),
					Language: basetypes.LanguageGo,
					Meta: map[string]any{
						"ecosystem":       basetypes.LanguageGo,
						"path":            basetypes.ModulePathStdlib,
						"version":         "",
						"module_kind":     basetypes.ModuleKindStdlib,
						"semantic_source": e.provider,
					},
				})
				e.nodesAdded++
			}
			e.stdlibCreated = true
		}
		e.moduleByPath[importPath] = stdlibModuleID
		return stdlibModuleID
	}

	if pkg.Module.Main {
		e.moduleByPath[importPath] = ""
		return ""
	}

	mod := pkg.Module
	if mod.Replace != nil {
		mod = mod.Replace
	}
	moduleID := goModuleNodeID(mod.Path, mod.Version)
	if existing := e.g.GetNode(moduleID); existing == nil {
		meta := map[string]any{
			"ecosystem":       basetypes.LanguageGo,
			"path":            mod.Path,
			"version":         mod.Version,
			"module_kind":     basetypes.ModuleKindModuleCache,
			"indirect":        mod.Indirect,
			"semantic_source": e.provider,
		}
		if pkg.Module.Replace != nil {
			meta["replace"] = mod.Path + "@" + mod.Version
			meta["replaced_path"] = pkg.Module.Path
		}
		e.g.AddNode(&basetypes.Node{
			ID:       moduleID,
			Kind:     basetypes.KindModule,
			Name:     shortModulePath(mod.Path),
			FilePath: externalFilePath(mod.Path),
			Language: basetypes.LanguageGo,
			Meta:     meta,
		})
		e.nodesAdded++
	}
	e.moduleByPath[importPath] = moduleID
	return moduleID
}
