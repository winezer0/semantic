package tstypes

import (
	"context"
	"fmt"
	"sort"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/pathmatch"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/tstypes/langspec"
)

// applier 承载单次语义增强流程中所有对图存储的读写操作。
// 单协程串行执行，避免原地修改关联边时产生数据竞争。
type applier struct {
	ctx          context.Context
	g            memstore.ContextStore
	spec         *langspec.LangSpec
	provider     string
	stampedNodes map[string]*basetypes.Node // 缓存待批量写入的节点，统一执行AddBatch批量提交
}

// newApplier 创建applier实例，初始化待提交节点缓存
func newApplier(ctx context.Context, g memstore.ContextStore, spec *langspec.LangSpec, provider string) *applier {
	return &applier{ctx: ctx, g: g, spec: spec, provider: provider, stampedNodes: make(map[string]*basetypes.Node)}
}

// supertypeKinds 返回父类/父接口允许匹配的节点类型集合：
// 默认与接收者类型集合一致；若语言配置spec扩展了父类支持类型，则使用扩展后的集合。
func (a *applier) supertypeKinds() map[basetypes.NodeKind]bool {
	if a.spec.SupertypeKinds != nil {
		return a.spec.SupertypeKinds
	}
	return receiverTypeKinds
}

// buildIndex 根据单文件解析事实 facts 构建当前文件的快速查询索引 fileIndex，
// 用于后续匹配继承关系、导入别名、类型节点、函数/方法节点，提升关联匹配效率。
func (a *applier) buildIndex(facts *fileFacts) (*fileIndex, error) {
	idx := &fileIndex{
		facts:   facts,
		imports: make(map[string]string, len(facts.imports)),
		types:   make(map[string]*basetypes.Node),
	}
	idx.superTypes = idx.types
	superKinds := a.supertypeKinds()
	if a.spec.SupertypeKinds != nil {
		idx.superTypes = make(map[string]*basetypes.Node)
	}
	for _, imp := range facts.imports {
		if imp.Local != "" {
			idx.imports[imp.Local] = imp.Path
		}
	}
	nodes, err := a.g.GetFileNodesContext(a.ctx, facts.file)
	if err != nil {
		return nil, fmt.Errorf("read file nodes %q: %w", facts.file, err)
	}
	for _, n := range nodes {
		if receiverTypeKinds[n.Kind] {
			if _, dup := idx.types[n.Name]; !dup {
				idx.types[n.Name] = n
			}
		}
		if a.spec.SupertypeKinds != nil && superKinds[n.Kind] {
			if _, dup := idx.superTypes[n.Name]; !dup {
				idx.superTypes[n.Name] = n
			}
		}
		if basetypes.IsCallableNodeKind(n.Kind) {
			idx.funcs = append(idx.funcs, n)
		}
	}
	return idx, nil
}

// applyAll 批量将全部文件的AST解析事实落地写入图存储，整体分为三大有序执行阶段：
// 1. supers（继承关系）→ 2. metas（元数据）→ 3. calls（调用关系）。
// 严格顺序约束：调用解析需要依赖继承关系和类型元数据。
func (a *applier) applyAll(all []*fileFacts, res *semtypes.EnrichResult) error {
	sort.Slice(all, func(i, j int) bool { return all[i].file < all[j].file })
	idxs := make([]*fileIndex, len(all))
	for i, facts := range all {
		idx, err := a.buildIndex(facts)
		if err != nil {
			return err
		}
		idxs[i] = idx
	}
	for i, facts := range all {
		for _, sf := range facts.supers {
			if err := a.applySuper(idxs[i], sf, res); err != nil {
				return err
			}
		}
	}
	for i, facts := range all {
		for _, mf := range facts.metas {
			a.applyMeta(idxs[i], mf, res)
		}
	}
	for i, facts := range all {
		for _, cf := range facts.calls {
			if err := a.applyCall(idxs[i], cf, res); err != nil {
				return err
			}
		}
	}
	return nil
}

// flush 将缓存的修改节点批量提交至图存储；
// 若使用磁盘持久化后端，原地修改节点Meta元数据会丢失变更，必须通过批量写入落地。
func (a *applier) flush() {
	if len(a.stampedNodes) == 0 {
		return
	}
	nodes := make([]*basetypes.Node, 0, len(a.stampedNodes))
	for _, n := range a.stampedNodes {
		nodes = append(nodes, n)
	}
	a.g.AddBatchContext(a.ctx, nodes, nil)
}

// --- 调用关系落地处理模块 ------------------------------------------------
// applyCall 处理单条函数调用事实，解析调用接收者类型、查找目标方法，成功匹配后创建/更新调用关联边
func (a *applier) applyCall(idx *fileIndex, cf callFact, res *semtypes.EnrichResult) error {
	recvType := cf.recvType
	if recvType == "" && cf.recvPendingCallee != "" {
		recvType = a.callableReturnType(idx, cf.recvPendingCallee)
	}
	var typeNode *basetypes.Node
	if recvType != "" {
		var err error
		typeNode, err = a.resolveTypeNode(idx, recvType)
		if err != nil {
			return err
		}
	} else if cf.recvIdent != "" {
		var err error
		typeNode, err = a.resolveTypeNode(idx, cf.recvIdent)
		if err != nil {
			return err
		}
	}
	if typeNode == nil {
		return nil
	}
	target := a.methodOn(typeNode, cf.method, 0)
	if target == nil {
		return nil
	}
	caller := idx.enclosingCallable(basetypes.LexicalPosition{Line: cf.line, Column: cf.column})
	if caller == nil || caller.ID == target.ID {
		return nil
	}
	return a.upgradeOrCreateCall(caller, target, cf, idx.facts.file, res)
}

// upgradeOrCreateCall refines only the same exact source occurrence.
// Existing target evidence is confirmed first; claimable aliases are retargeted.
// Other positions, unknown spans, and stronger conflicting evidence remain intact.
func (a *applier) upgradeOrCreateCall(caller, target *basetypes.Node, cf callFact, file string, res *semtypes.EnrichResult) error {
	outs, err := a.g.GetOutEdgesContext(a.ctx, caller.ID)
	if err != nil {
		return fmt.Errorf("read caller edges: %w", err)
	}
	for _, e := range outs {
		if sameCallOccurrence(e, cf, file) && e.To == target.ID {
			if a.confirmAST(e) {
				res.EdgesConfirmed++
			}
			return nil
		}
	}
	for _, e := range outs {
		if !sameCallOccurrence(e, cf, file) {
			continue
		}
		info, err := enrich.ReadEdgeTargetInfo(a.ctx, a.g, e)
		if err != nil {
			return fmt.Errorf("read semantic call target: %w", err)
		}
		if cf.method == "" || info.TrailingName() != cf.method {
			continue
		}
		if !a.claimable(e) {
			break
		}
		if err := a.replaceASTEdge(e, target.ID, e.Kind); err != nil {
			return fmt.Errorf("replace call edge: %w", err)
		}
		res.EdgesConfirmed++
		return nil
	}
	a.addASTEdge(caller.ID, target.ID, basetypes.EdgeCalls, file, cf.span)
	res.EdgesAdded++
	return nil
}

// --- 父类/父接口继承关系 ------------------------------------------------
// applySuper 处理单条继承/实现语义事实，生成或更新类型与父类型之间的extends/implements关联边
func (a *applier) applySuper(idx *fileIndex, sf superFact, res *semtypes.EnrichResult) error {
	typeNode, ok := idx.superTypes[sf.typeName]
	if !ok {
		return nil
	}
	superNode, err := a.resolveSuperNode(idx, sf.superName)
	if err != nil {
		return err
	}
	if superNode == nil || superNode.ID == typeNode.ID {
		return nil
	}
	kind := sf.kind
	if kind == "" {
		if superNode.Kind == basetypes.KindInterface {
			kind = basetypes.EdgeImplements
		} else {
			kind = basetypes.EdgeExtends
		}
	}
	outs, _ := a.g.GetOutEdgesContext(a.ctx, typeNode.ID)
	for _, e := range outs {
		if e.Kind == kind && e.To == superNode.ID {
			if a.confirmAST(e) {
				res.EdgesConfirmed++
			}
			return nil
		}
	}
	// 第二遍：查找可 retarget 的现有 extends/implements 边。
	// 名称可匹配时按名称匹配；对于完全没有名称信息的 stub 边（为空或 UNRS 无 Name），按 kind 匹配。
	for _, e := range outs {
		if e.Kind != basetypes.EdgeExtends && e.Kind != basetypes.EdgeImplements {
			continue
		}
		if !a.claimable(e) {
			continue
		}
		info, err := enrich.ReadEdgeTargetInfo(a.ctx, a.g, e)
		if err != nil {
			return fmt.Errorf("read semantic supertype target: %w", err)
		}
		if info.TrailingName() != sf.superName && !isUnresolvableStub(e, info) {
			continue
		}
		if e.Kind == kind {
			if err := a.replaceASTEdge(e, superNode.ID, kind); err != nil {
				return err
			}
			res.EdgesConfirmed++
			return nil
		}
		// A C# base-list classification change replaces only the matched occurrence.
		if err := a.replaceASTEdge(e, superNode.ID, kind); err != nil {
			return err
		}
		res.EdgesAdded++
		return nil
	}
	a.addASTEdge(typeNode.ID, superNode.ID, kind, idx.facts.file, basetypes.SyntaxFact{StartLine: sf.line})
	res.EdgesAdded++
	return nil
}

// isUnresolvableStub permits an unresolved or unnamed target to be bound within the same super relation.
func isUnresolvableStub(edge *basetypes.Edge, info pathmatch.NodeInfo) bool {
	return edge.To == "" || edge.HasUnresolvedTarget() || info.Name == "" && info.Module == "" && info.QualifiedName == ""
}

// --- 节点元数据 ----------------------------------------------------------
// applyMeta 处理单条元数据事实，为目标节点补充语义元信息；不会覆盖已存在的元数据字段，修改节点后缓存待批量刷入图存储
func (a *applier) applyMeta(idx *fileIndex, mf metaFact, res *semtypes.EnrichResult) {
	var node *basetypes.Node
	if mf.owner != "" {
		node = a.findMember(idx, mf.owner, mf.name)
	} else if mf.line > 0 {
		node = idx.declaredCallable(mf.line)
		if node != nil && node.StartLine != mf.line {
			node = nil
		}
	}
	if node == nil {
		return
	}
	if node.Meta != nil {
		if existing, ok := node.Meta[mf.key].(string); ok && existing != "" {
			return
		}
	}
	enrich.EnrichNodeMeta(node, mf.key, mf.value, a.provider)
	a.stampedNodes[node.ID] = node
	res.NodesEnriched++
}

// findMember 在当前文件内查找归属指定所有者、名称匹配的字段/变量节点，依靠节点Meta中receiver标识匹配所有者
func (a *applier) findMember(idx *fileIndex, owner, name string) *basetypes.Node {
	nodes, _ := a.g.GetFileNodesContext(a.ctx, idx.facts.file)
	for _, n := range nodes {
		if n.Name != name {
			continue
		}
		if n.Kind != basetypes.KindField && n.Kind != basetypes.KindVariable {
			continue
		}
		if recv, _ := n.Meta[basetypes.MetaReceiver].(string); recv == owner {
			return n
		}
	}
	return nil
}
