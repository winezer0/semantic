package tstypes

import (
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/tstypes/langspec"
)

// fileFacts 单个文件经过绑定器AST遍历后产出的纯语法解析结果，不持有任何图存储对象引用；
// 因此语法解析遍历阶段可并发多工作协程执行，图数据落地阶段统一独占读写。
type fileFacts struct {
	file string // 当前分析文件在图中存储的文件路径FileID
	//pkgName    string            // 当前文件所属代码级包名（语言包名）
	repoPrefix string            // 当前文件所属仓库前缀（多仓库隔离标识，单仓库模式留空）
	imports    []langspec.Import // 文件全部导入语句解析结果
	calls      []callFact        // 文件内所有方法调用位点信息
	supers     []superFact       // 文件内所有类/接口继承、实现关系
	metas      []metaFact        // 待填充到图节点的语义元数据记录
}

// callFact 一条带接收者限定的函数调用位点，存储绑定器可推导到的接收者类型线索；
// recvType / recvPendingCallee / recvIdent 通常仅其中一个有值，
// 落地阶段按该优先级依次解析，均无法匹配合法图类型节点则丢弃该调用记录。
type callFact struct {
	line   int                  // 1-based call line
	column int                  // One-based UTF-8 byte column; zero means unknown.
	span   basetypes.SyntaxFact // Exact half-open AST occurrence, without source text.
	method string               // 被调用方法名
	// recvType 已确定的接收者类型名称
	// 来源：类型注解、new构造函数推导、局部变量类型传递
	recvType string
	// recvPendingCallee 接收者是普通函数调用赋值而来（例 u = build_user()）时填入函数名
	// 落地阶段会解析该函数在图中的返回类型，作为本次调用的接收者类型
	recvPendingCallee string
	// recvIdent 接收者是无作用域绑定的裸标识符，代表静态/类限定调用候选
	// 仅当该标识符能匹配到图中真实类型节点时，才会生成调用边
	recvIdent string
}

// superFact 单条显式声明的父类型关系记录
// 两端typeName、superName仅为文本名称，需要在落地阶段去图中查找对应节点建立关联边
type superFact struct {
	typeName  string             // 子类/实现类名称
	superName string             // 父类/父接口名称
	kind      basetypes.EdgeKind // 关联边类型：extends继承 / implements实现；空值时根据解析后的父节点类型自动判定
	line      int                // 继承/实现声明所在行号
}

// metaFact 单条节点元数据填充指令，用于给图中符号节点的Meta字典写入键值对
// 两种匹配目标节点的模式：1. 通过(所有者+名称)匹配字段；2. 通过声明行行号匹配函数/类型节点
type metaFact struct {
	key   string // 元数据键名（如return_type、semantic_type）
	value string // 元数据对应值
	owner string // 字段归属的接收者类型名称，仅字段元数据填充使用；行匹配模式填空
	name  string // 字段名称，仅字段元数据填充使用；行匹配模式填空
	line  int    // 声明行号，用于匹配函数、类型节点
}
