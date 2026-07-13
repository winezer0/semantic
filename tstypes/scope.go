package tstypes

// bindingState 单个变量名的类型绑定状态，遵循「轻度单赋值」约束规则
// 规则：第一次有效的类型绑定生效；后续冲突/无法推导类型的重新赋值会标记该绑定为污染
// 被污染的变量后续不再用于任何类型推导，避免基于不确定类型生成错误关联边
type bindingState struct {
	typ           string // 变量推导得到的类型名称，空代表无确定类型
	pendingCallee string // 变量由普通函数调用赋值时，存储对应函数名，待后续解析返回类型
	poisoned      bool   // 污染标记：true代表存在冲突赋值，该变量类型不可信
}

// scopeKind 作用域类型枚举：文件、类型(类/接口)、函数
type scopeKind int

const (
	scopeFile scopeKind = iota // 文件顶层全局作用域
	scopeType                  // 类型作用域：类、接口、结构体、模块等
	scopeFunc                  // 函数/方法局部作用域
)

// scopeEnv 作用域环境结构体，维护作用域嵌套链、作用域类型、当前类型名称、局部变量绑定表
type scopeEnv struct {
	parent   *scopeEnv                // 父级作用域，形成链式查找结构
	kind     scopeKind                // 当前作用域类型
	typeName string                   // 仅scopeType类型作用域有效：存储当前类型名称
	vars     map[string]*bindingState // 当前作用域内所有局部变量的绑定状态映射
}

// newScope 创建一个新的作用域，绑定父作用域与作用域类型，初始化空变量映射表
func newScope(parent *scopeEnv, kind scopeKind) *scopeEnv {
	return &scopeEnv{parent: parent, kind: kind, vars: make(map[string]*bindingState)}
}

// lookup 沿作用域向上递归查找指定变量名的绑定状态，找不到返回nil
func (s *scopeEnv) lookup(name string) *bindingState {
	for e := s; e != nil; e = e.parent {
		if st, ok := e.vars[name]; ok {
			return st
		}
	}
	return nil
}

// enclosingTypeName 向上遍历作用域链，返回最近一层类型作用域的类型名称，无类型作用域返回空串
func (s *scopeEnv) enclosingTypeName() string {
	for e := s; e != nil; e = e.parent {
		if e.kind == scopeType {
			return e.typeName
		}
	}
	return ""
}

// nearestTypeScope 向上遍历作用域链，返回最近一层类型作用域对象，不存在返回nil
func (s *scopeEnv) nearestTypeScope() *scopeEnv {
	for e := s; e != nil; e = e.parent {
		if e.kind == scopeType {
			return e
		}
	}
	return nil
}

// bind 执行轻度单赋值绑定规则：首次绑定生效；后续赋值类型/待解析函数不一致则污染变量，永久标记为不可用。
//
// 污染后的变量仍然可在作用域中查到（lookup 返回非 nil），但 walk 中所有读取该变量的
// 代码都会检查 poisoned 标记并跳过类型推导。这样设计是为了：
//   - 避免基于过时类型生成错误关联边
//   - 保留变量已被赋值的记忆，使后续同名赋值不再触发新的绑定尝试
func (s *scopeEnv) bind(name string, typ, pendingCallee string) {
	if name == "" {
		return
	}
	if st := s.lookup(name); st != nil {
		if st.poisoned {
			// 变量已被污染：忽略本次赋值。污染状态的变量永久不可信，
			// 后续所有读取它的代码都会跳过类型推导，因此无需再处理。
			return
		}
		if typ != st.typ || pendingCallee != st.pendingCallee {
			// 类型冲突：本次赋值的类型/待解析函数与首次绑定不一致。
			// 标记为污染，清空已有类型信息。变量后续不再用于类型推导，
			// 直到离开作用域被回收。
			st.typ = ""
			st.pendingCallee = ""
			st.poisoned = true
		}
		return
	}
	s.vars[name] = &bindingState{typ: typ, pendingCallee: pendingCallee}
}
