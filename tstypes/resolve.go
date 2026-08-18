package tstypes

import (
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
)

// receiverTypeKinds 定义方法调用接收者允许匹配的节点类型集合：
// 方法仅挂载在类型定义、接口两类节点上。
var receiverTypeKinds = map[basetypes.NodeKind]bool{
	basetypes.KindType:      true,
	basetypes.KindInterface: true,
}

// resolveTypeNode 将裸类型名解析为图中的类型节点
// 解析优先级策略：
// 1. 优先查找当前文件内定义的类型；
// 2. 其次根据导入别名提示匹配跨文件类型；
// 3. 最后匹配仓库内全局唯一同名类型。
func (a *applier) resolveTypeNode(idx *fileIndex, name string) (*basetypes.Node, error) {
	return a.resolveNodeOfKinds(idx, name, idx.types, receiverTypeKinds)
}

// resolveSuperNode 基于语言规范扩展的父类节点类型集合做名称解析，逻辑流程与 resolveTypeNode 完全一致
func (a *applier) resolveSuperNode(idx *fileIndex, name string) (*basetypes.Node, error) {
	return a.resolveNodeOfKinds(idx, name, idx.superTypes, a.supertypeKinds())
}

// resolveNodeOfKinds 通用名称解析底层实现，统一封装「当前文件查找 → 导入提示匹配 → 全局唯一匹配」三段式逻辑
func (a *applier) resolveNodeOfKinds(idx *fileIndex, name string, sameFile map[string]*basetypes.Node, kinds map[basetypes.NodeKind]bool) (*basetypes.Node, error) {
	if name == "" {
		return nil, nil
	}
	// 第一步：优先查找当前文件内定义的同名节点
	if n, ok := sameFile[name]; ok {
		return n, nil
	}
	// 第二步：查询仓库内所有符合类型约束的同名候选节点
	candidates, err := a.typeCandidates(idx, name, kinds)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	// 第三步：存在导入别名路径提示，按导入路径过滤候选
	if hint, ok := idx.imports[name]; ok && hint != "" {
		var matched []*basetypes.Node
		for _, c := range candidates {
			if importMatches(c.FilePath, c.PkgName, hint, idx.facts.file) {
				matched = append(matched, c)
			}
		}
		if len(matched) == 1 {
			return matched[0], nil
		}
		return nil, nil
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return nil, nil
}

// typeCandidates 查找图中名称匹配、节点类型匹配、语言匹配的全部候选节点。
// 使用全局搜索而非按仓库过滤，因为类型可能来自不同包（跨包引用由导入提示做精准匹配）。
// 多仓库场景下若候选超过一个，优先返回与当前文件同仓库的节点。
func (a *applier) typeCandidates(idx *fileIndex, name string, kinds map[basetypes.NodeKind]bool) ([]*basetypes.Node, error) {
	raw, err := a.g.FindNodesByNameContext(a.ctx, name)
	if err != nil {
		return nil, err
	}
	lang := a.languageSet()
	var out []*basetypes.Node
	for _, c := range raw {
		if !kinds[c.Kind] {
			continue
		}
		if !lang[c.Language] {
			continue
		}
		out = append(out, c)
	}
	// 多仓库场景：优先返回与当前文件同仓库的节点
	if idx.facts.repoPrefix != "" && len(out) > 1 {
		var sameRepo []*basetypes.Node
		for _, c := range out {
			if c.RepoPrefix == idx.facts.repoPrefix {
				sameRepo = append(sameRepo, c)
			}
		}
		if len(sameRepo) > 0 {
			return sameRepo, nil
		}
	}
	return out, nil
}

// languageSet 构建当前语言规范支持的语言集合，用于过滤非目标语言节点
func (a *applier) languageSet() map[string]bool {
	set := make(map[string]bool, len(a.spec.Languages))
	for _, l := range a.spec.Languages {
		set[l] = true
	}
	return set
}

// importMatches 判断候选类型文件路径是否与导入路径提示匹配
func importMatches(candidateFile, candidatePrefix, hint, importerFile string) bool {
	cand := strings.TrimSuffix(candidateFile, filepath.Ext(candidateFile))
	if strings.HasPrefix(hint, "./") || strings.HasPrefix(hint, "../") {
		base := importerFile
		if i := strings.LastIndex(base, "/"); i >= 0 {
			base = base[:i]
		} else {
			base = ""
		}
		resolved := filepath.ToSlash(filepath.Join(base, hint))
		return pathSegSuffix(cand, resolved) ||
			pathSegSuffix(cand, resolved+"/index")
	}
	hint = strings.Trim(hint, "/")
	if hint == "" {
		return false
	}
	// 第一优先：直接使用候选路径匹配（candidateFile 已包含正确路径）
	if pathSegSuffix(cand, hint) ||
		pathSegSuffix(cand, hint+"/__init__") ||
		pathSegSuffix(cand, hint+"/mod") {
		return true
	}
	// 第二优先：import hint 以候选路径结尾（Java 全路径导入：hint=testdata/java/iface/VulnRunner, cand=iface/VulnRunner）
	if pathSegSuffix(hint, cand) {
		return true
	}
	// 第三优先：剥离 PkgName 前缀后重试（多仓库模式下 FilePath 携带仓库前缀）
	if candidatePrefix != "" {
		// PkgName 可能使用点号分隔（如 testdata.java.common），同时尝试点号和斜杠格式
		prefixVariants := []string{candidatePrefix, strings.ReplaceAll(candidatePrefix, ".", "/")}
		seen := map[string]bool{}
		for _, prefix := range prefixVariants {
			if seen[prefix] {
				continue
			}
			seen[prefix] = true
			stripped := strings.TrimPrefix(cand, prefix+"/")
			if stripped != cand {
				return pathSegSuffix(stripped, hint) ||
					pathSegSuffix(stripped, hint+"/__init__") ||
					pathSegSuffix(stripped, hint+"/mod")
			}
		}
	}
	return false
}

// pathSegSuffix 判断目标路径 cand 是否等于 want，或以 "/want" 作为完整路径分段后缀
func pathSegSuffix(cand, want string) bool {
	return cand == want || strings.HasSuffix(cand, "/"+want)
}

// methodOn 在指定类型节点及其继承链上查找同名方法
func (a *applier) methodOn(typeNode *basetypes.Node, method string, depth int) *basetypes.Node {
	if typeNode == nil || depth > extendsWalkDepth {
		return nil
	}
	var fromIDs []string
	inEdges, _ := a.g.GetInEdgesContext(a.ctx, typeNode.ID)
	for _, e := range inEdges {
		if e.Kind == basetypes.EdgeMemberOf {
			fromIDs = append(fromIDs, e.From)
		}
	}
	var matches []*basetypes.Node
	if len(fromIDs) > 0 {
		nodes, _ := a.g.GetNodesByIDsContext(a.ctx, fromIDs)
		for _, n := range nodes {
			if n.Kind == basetypes.KindMethod && n.Name == method {
				matches = append(matches, n)
			}
		}
	}
	switch len(matches) {
	case 1:
		return matches[0]
	case 0:
		outs, _ := a.g.GetOutEdgesContext(a.ctx, typeNode.ID)
		for _, e := range outs {
			if e.Kind != basetypes.EdgeExtends || basetypes.IsUnresolvedTarget(e.To) {
				continue
			}
			parent, _ := a.g.GetNodeContext(a.ctx, e.To)
			if parent == nil || (parent.Kind != basetypes.KindType && parent.Kind != basetypes.KindInterface) {
				continue
			}
			if m := a.methodOn(parent, method, depth+1); m != nil {
				return m
			}
		}
	}
	return nil
}

// callableReturnType 根据调用函数裸名称解析其标准化返回类型名
func (a *applier) callableReturnType(idx *fileIndex, callee string) string {
	var match *basetypes.Node
	for _, n := range idx.funcs {
		if n.Name == callee {
			if match != nil {
				return ""
			}
			match = n
		}
	}
	if match == nil {
		raw, _ := a.g.FindNodesByNameContext(a.ctx, callee)
		lang := a.languageSet()
		for _, c := range raw {
			if c.Kind != basetypes.KindFunction && c.Kind != basetypes.KindMethod {
				continue
			}
			if !lang[c.Language] {
				continue
			}
			if match != nil {
				return ""
			}
			match = c
		}
	}
	if match == nil || match.Meta == nil {
		return ""
	}
	rt, _ := match.Meta[basetypes.MetaReturnType].(string)
	return a.spec.Normalize(rt)
}
