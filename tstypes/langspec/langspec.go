package langspec

import (
	"github.com/winezer0/parser/basetypes"
	sitter "github.com/winezer0/parser/tsitter"
)

// Binding 单个带名称、可选带类型的绑定对象，用于参数或类字段
type Binding struct {
	Name string
	Type string
	Line int
}

// LocalBind 局部变量声明/赋值语句的解析结果
type LocalBind struct {
	Name     string
	DeclType string
	Init     *sitter.Node
	Field    bool
}

// SuperRef 类型声明中一条父类/父接口关系记录
type SuperRef struct {
	Name string
	Kind basetypes.EdgeKind
	Line int
}

// Import 一条导入别名映射记录
type Import struct {
	Local string
	Path  string
}

// LangSpec 通用引擎的语言适配配置
type LangSpec struct {
	ProviderName   string
	Languages      []string
	GrammarFor     func(filePath string) *sitter.Language
	TypeDeclTypes  map[string]bool
	FuncDeclTypes  map[string]bool
	SelfName       string
	TypeDeclName   func(n *sitter.Node, src []byte) string
	Supertypes     func(n *sitter.Node, src []byte) []SuperRef
	Fields         func(n *sitter.Node, src []byte) []Binding
	Params         func(fn *sitter.Node, src []byte) []Binding
	ReturnType     func(fn *sitter.Node, src []byte) string
	LocalBinding   func(n *sitter.Node, src []byte) (LocalBind, bool)
	Call           func(n *sitter.Node, src []byte) (recv *sitter.Node, method string, ok bool)
	NewExprType    func(n *sitter.Node, src []byte) string
	FieldRef       func(n *sitter.Node, src []byte) (string, bool)
	Imports        func(root *sitter.Node, src []byte) []Import
	SupertypeKinds map[basetypes.NodeKind]bool
	NormalizeType  func(t string) string
}
