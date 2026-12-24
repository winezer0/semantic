package tstypes

import (
	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
	"github.com/winezer0/semantic/tstypes/langspec"
)

// binder 单个文件的AST遍历绑定器，负责遍历语法树、维护作用域、提取导入/调用/继承/元数据事实存入fileFacts
type binder struct {
	spec  *langspec.LangSpec
	src   []byte
	facts *fileFacts
	// fieldsByType is the file-level pre-pass result: declared (and
	// conventionally initialised) field types per type name. Seeding
	// every type scope from it lets a method body resolve fields
	// declared after it — and, for Rust, fields declared on the struct
	// while the method lives in a separate impl block.
	fieldsByType map[string]map[string]string
}

// newBinder 初始化文件绑定器实例，初始化字段类型映射表
func newBinder(spec *langspec.LangSpec, src []byte, facts *fileFacts) *binder {
	return &binder{spec: spec, src: src, facts: facts, fieldsByType: make(map[string]map[string]string)}
}

// run 绑定器入口方法：先预扫描收集所有类型字段，创建文件顶层作用域、解析导入语句，再递归遍历整棵AST语法树提取各类语义事实
func (b *binder) run(root *sitter.Node) {
	if root == nil {
		return
	}
	b.prepassFields(root)
	fileScope := newScope(nil, scopeFile)
	if b.spec.Imports != nil {
		b.facts.imports = b.spec.Imports(root, b.src)
	}
	b.walk(root, fileScope)
}

// prepassFields 预遍历AST，提前收集文件内所有类型声明的字段名称与对应类型，存入fieldsByType；
// 同时生成字段语义类型元数据metaFact，解决方法定义在字段前、Rust impl与struct分离导致的字段解析问题
func (b *binder) prepassFields(n *sitter.Node) {
	if n == nil {
		return
	}
	if b.spec.TypeDeclTypes[n.Type()] && b.spec.TypeDeclName != nil {
		if name := b.spec.TypeDeclName(n, b.src); name != "" && b.spec.Fields != nil {
			fields := b.fieldsByType[name]
			if fields == nil {
				fields = make(map[string]string)
				b.fieldsByType[name] = fields
			}
			for _, f := range b.spec.Fields(n, b.src) {
				typ := b.spec.Normalize(f.Type)
				if prev, ok := fields[f.Name]; ok && prev != typ {
					// Conflicting declarations degrade to unknown —
					// same rule as local rebinds.
					fields[f.Name] = ""
					continue
				}
				fields[f.Name] = typ
				if typ != "" {
					b.facts.metas = append(b.facts.metas, metaFact{
						key: basetypes.MetaSemanticType, value: typ, owner: name, name: f.Name,
					})
				}
			}
		}
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		b.prepassFields(n.NamedChild(i))
	}
}

// walk 递归遍历单个AST节点，按节点类型分别处理类型声明、函数声明、局部变量赋值、方法调用，创建对应子作用域并递归遍历子节点
func (b *binder) walk(n *sitter.Node, env *scopeEnv) {
	if n == nil {
		return
	}
	t := n.Type()
	if b.spec.TypeDeclTypes[t] && b.spec.TypeDeclName != nil {
		name := b.spec.TypeDeclName(n, b.src)
		if name != "" {
			if b.spec.Supertypes != nil {
				for _, s := range b.spec.Supertypes(n, b.src) {
					super := b.spec.Normalize(s.Name)
					if super == "" || super == name {
						continue
					}
					b.facts.supers = append(b.facts.supers, superFact{
						typeName: name, superName: super, kind: s.Kind, line: s.Line,
					})
				}
			}
			tEnv := newScope(env, scopeType)
			tEnv.typeName = name
			for fname, ftyp := range b.fieldsByType[name] {
				tEnv.vars[fname] = &bindingState{typ: ftyp}
			}
			b.walkChildren(n, tEnv)
			return
		}
	}
	if b.spec.FuncDeclTypes[t] {
		fEnv := newScope(env, scopeFunc)
		if b.spec.Params != nil {
			for _, p := range b.spec.Params(n, b.src) {
				fEnv.vars[p.Name] = &bindingState{typ: b.spec.Normalize(p.Type)}
			}
		}
		if b.spec.ReturnType != nil {
			if rt := b.spec.Normalize(b.spec.ReturnType(n, b.src)); rt != "" {
				b.facts.metas = append(b.facts.metas, metaFact{
					key: basetypes.MetaReturnType, value: rt, line: langspec.NodeLine(n),
				})
			}
		}
		b.walkChildren(n, fEnv)
		return
	}
	if b.spec.LocalBinding != nil {
		if lb, ok := b.spec.LocalBinding(n, b.src); ok {
			typ := b.spec.Normalize(lb.DeclType)
			pending := ""
			if typ == "" || isInferenceKeyword(typ) {
				typ, pending = b.exprType(lb.Init, env)
			}
			if lb.Field {
				if ts := env.nearestTypeScope(); ts != nil {
					ts.bind(lb.Name, typ, pending)
				}
			} else {
				env.bind(lb.Name, typ, pending)
			}
		}
	}
	if b.spec.Call != nil {
		if recv, method, ok := b.spec.Call(n, b.src); ok && method != "" {
			if cf, grounded := b.receiverFact(recv, env); grounded {
				cf.line = langspec.NodeLine(n)
				cf.column = basetypes.SourceColumnFromTreeSitterColumn(n.StartPoint().Column)
				cf.span = basetypes.SyntaxFact{Type: n.Type(), StartByte: n.StartByte(), EndByte: n.EndByte(),
					StartLine: cf.line, StartCol: cf.column,
					EndLine: basetypes.SourceLineFromTreeSitterRow(n.EndPoint().Row),
					EndCol:  basetypes.SourceColumnFromTreeSitterColumn(n.EndPoint().Column)}
				cf.method = method
				b.facts.calls = append(b.facts.calls, cf)
			}
		}
	}
	b.walkChildren(n, env)
}

// walkChildren 遍历当前节点所有命名子节点，复用当前作用域递归处理
func (b *binder) walkChildren(n *sitter.Node, env *scopeEnv) {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		b.walk(n.NamedChild(i), env)
	}
}

// exprType 解析初始化表达式，返回推导类型名与待解析裸函数名；两者均为空代表无法推导类型
func (b *binder) exprType(init *sitter.Node, env *scopeEnv) (string, string) {
	if init == nil {
		return "", ""
	}
	if b.spec.NewExprType != nil {
		if t := b.spec.Normalize(b.spec.NewExprType(init, b.src)); t != "" {
			return t, ""
		}
	}
	if langspec.IdentifierLike(init.Type()) {
		if st := env.lookup(init.Content(b.src)); st != nil && !st.poisoned {
			return st.typ, st.pendingCallee
		}
		return "", ""
	}
	if b.spec.FieldRef != nil {
		if fname, ok := b.spec.FieldRef(init, b.src); ok {
			if ts := env.nearestTypeScope(); ts != nil {
				if st, found := ts.vars[fname]; found && !st.poisoned {
					return st.typ, st.pendingCallee
				}
			}
			return "", ""
		}
	}
	if callee := bareCallee(init, b.src); callee != "" {
		return "", callee
	}
	return "", ""
}

// receiverFact 解析调用表达式的接收者AST节点，推导对应的接收者类型线索封装为callFact；
// 若接收者表达式链式嵌套、绑定被污染、无有效类型线索则返回false丢弃该调用
func (b *binder) receiverFact(recv *sitter.Node, env *scopeEnv) (callFact, bool) {
	if recv == nil {
		return callFact{}, false
	}
	text := recv.Content(b.src)
	if b.spec.SelfName != "" && text == b.spec.SelfName {
		if tn := env.enclosingTypeName(); tn != "" {
			return callFact{recvType: tn}, true
		}
		return callFact{}, false
	}
	if b.spec.FieldRef != nil {
		if fname, ok := b.spec.FieldRef(recv, b.src); ok {
			if ts := env.nearestTypeScope(); ts != nil {
				if st, found := ts.vars[fname]; found && !st.poisoned && st.typ != "" {
					return callFact{recvType: st.typ}, true
				}
			}
			return callFact{}, false
		}
	}
	if langspec.IdentifierLike(recv.Type()) {
		if st := env.lookup(text); st != nil {
			if st.poisoned {
				return callFact{}, false
			}
			if st.typ != "" {
				return callFact{recvType: st.typ}, true
			}
			if st.pendingCallee != "" {
				return callFact{recvPendingCallee: st.pendingCallee}, true
			}
			return callFact{}, false
		}
		// Unbound identifier: a static / type-qualified call candidate.
		// The apply phase only acts when it resolves to a type node.
		return callFact{recvIdent: text}, true
	}
	if b.spec.NewExprType != nil {
		if t := b.spec.Normalize(b.spec.NewExprType(recv, b.src)); t != "" {
			return callFact{recvType: t}, true
		}
	}
	return callFact{}, false
}

// bareCallee 当 n 是一个调用表达式且其函数为裸标识符时，返回调用者名称；否则返回 ""。
// 处理语法中的两种常见形式（带有 `function` 字段的call / call_expression / invocation_expression）。
func bareCallee(n *sitter.Node, src []byte) string {
	switch n.Type() {
	case "call", "call_expression", "invocation_expression":
		if fn := n.ChildByFieldName("function"); fn != nil && fn.Type() == "identifier" {
			return fn.Content(src)
		}
	}
	return ""
}

// isInferenceKeyword 判断文本是否为语言的类型自动推导关键字(var/let/auto)，命中则放弃字面类型、改用初始化表达式推导类型
func isInferenceKeyword(t string) bool {
	switch t {
	case "var", "let", "auto":
		return true
	}
	return false
}
