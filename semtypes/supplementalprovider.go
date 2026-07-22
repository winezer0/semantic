package semtypes

// SupplementalProvider 是一个可选接口。语义服务实现该接口后，将不再参与同语言的优先级竞争调度：
// 它不会和其他服务抢占单语言执行席位，只要自身启用且可用，就会在胜出的主服务之外额外并行执行。
// 进程内内置的 tree-sitter 类型解析器均实现了该接口，使其能够与 LSP / SCIP 类服务共存运行。
// 这类基于抽象语法树(AST)生成的关系数据不会覆盖编译器级别的高可信关联边；
// 同时对于没有外部语言工具链的编程语言，也能依靠它完成基础带类型信息的语义增强。
type SupplementalProvider interface {
	Supplemental() bool
}

// IsSupplemental checks whether a semantic service instance is a supplemental service.
func IsSupplemental(p Provider) bool {
	sp, ok := p.(SupplementalProvider)
	return ok && sp.Supplemental()
}
