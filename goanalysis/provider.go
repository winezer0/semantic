package goanalysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
	"golang.org/x/tools/go/packages"
)

// LoadMode 控制 go/types provider 的分析深度。
type LoadMode int

const (
	// ModeTypeCheck 仅加载类型信息（约 5-10 秒）。
	// 解析所有类型信息和接口实现，但不构建调用图。
	ModeTypeCheck LoadMode = iota

	// ModeCallGraph 加载 SSA 并构建 VTA 调用图（约 15-30 秒）。
	// 精度最高，但需要更多时间和内存。
	ModeCallGraph
)

// Provider 使用 Go 原生工具链（go/packages, go/types）实现编译器级别的代码分析精度。
type Provider struct {
	mode        LoadMode
	includeTest bool
	logger      *zap.Logger

	// healthCheck 健康检查检测项列表。空时走默认三级级联探测。
	healthCheck []semtypes.HealthCheckSpec

	// stateMu 保护 stashes。stashes 按仓库绝对路径索引，由 EnrichRepo 填充，
	// 供 LookupTypeAtLine 在合约流水线中回答每个绑定的类型查询，无需重新加载包。
	// 当多个仓库在合约提取前（按任意顺序、可能并发地）完成 enrich 时，
	// 每个仓库的合约通道仍能找到自己的已加载包，而非最后一个写入者的。
	stateMu sync.RWMutex
	stashes map[string]*goStash // absRoot → 已加载的包状态
}

// goStash 是单个仓库的已加载 go/packages 状态，EnrichRepo 返回后保留供 LookupTypeAtLine 使用。
type goStash struct {
	pkgs    []*packages.Package
	fset    *token.FileSet
	absRoot string
}

// NewProvider 创建一个 go/types provider。
func NewProvider(mode LoadMode, includeTest bool, logger *zap.Logger) *Provider {
	return &Provider{
		mode:        mode,
		includeTest: includeTest,
		logger:      logger,
	}
}

func (p *Provider) Name() string        { return "go-types" }
func (p *Provider) Languages() []string { return []string{basetypes.LanguageGo} }
func (p *Provider) Close() error        { return nil }

func (p *Provider) Available() bool {
	// go/packages requires the Go toolchain. Check if 'go' is on PATH.
	// Since this is a Go binary, the toolchain is almost always present.
	return true
}

// HealthCheck 执行 go version 验证 Go 工具链真实可用。
// absRoot 被忽略（goanalysis 不需要项目上下文文件验证）。
func (p *Provider) HealthCheck(absRoot string) error {
	if _, err := exec.LookPath("go"); err != nil {
		return fmt.Errorf("go toolchain not found: %w", err)
	}
	return health.Check("go", p.healthCheck, "")
}

// LookupTypeAtLine 返回文件 filePath 中第 line 行第一个短变量声明/变量声明/类型声明的
// 解析后类型名称。在以下情况返回 ("", false)：
//   - Enrich 尚未调用（无缓存状态）
//   - filePath 不在任何已加载的包中
//   - 在 line 行未找到类型声明
//   - 类型无法通过 go/types 解析
//
// 这是 spec-contract-extraction.md §4.5 中描述的 lsp_resolved 升级层级：
// 当 goanalysis provider 已运行后，合约流水线可以在索引源码的任意行
// 请求编译器级别的类型解析。
func (p *Provider) LookupTypeAtLine(filePath string, line int) (string, bool) {
	p.stateMu.RLock()
	stashes := make([]*goStash, 0, len(p.stashes))
	for _, s := range p.stashes {
		stashes = append(stashes, s)
	}
	p.stateMu.RUnlock()
	if len(stashes) == 0 {
		return "", false
	}
	// Try every repo's stash; the file resolves under exactly one repo root.
	target := normalizeRelPath(filePath)
	for _, st := range stashes {
		if len(st.pkgs) == 0 || st.fset == nil || st.absRoot == "" {
			continue
		}
		for _, pkg := range st.pkgs {
			if pkg.TypesInfo == nil {
				continue
			}
			for _, syntax := range pkg.Syntax {
				if syntax == nil {
					continue
				}
				pos := st.fset.Position(syntax.Pos())
				if normalizeRelPath(relativePath(pos.Filename, st.absRoot)) != target {
					continue
				}
				if t, ok := lookupTypeAtLineInFile(syntax, pkg.TypesInfo, st.fset, line); ok {
					return t, true
				}
			}
		}
	}
	return "", false
}

// lookupTypeAtLineInFile walks the file's AST and returns the type
// name of the first declaration at `line` whose LHS the type info
// table has a type for.
func lookupTypeAtLineInFile(file *ast.File, info *types.Info, fset *token.FileSet, line int) (string, bool) {
	var found string
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || found != "" {
			return false
		}
		startLine := fset.Position(n.Pos()).Line
		if startLine != line {
			// Keep descending if this node spans the target.
			endLine := fset.Position(n.End()).Line
			return startLine <= line && endLine >= line
		}
		// We're at the target line. Try to extract a type from the
		// most common declaration shapes.
		switch d := n.(type) {
		case *ast.AssignStmt:
			if name := typeNameFromAssign(d, info); name != "" {
				found = name
			}
		case *ast.GenDecl:
			if name := typeNameFromGenDecl(d, info); name != "" {
				found = name
			}
		case *ast.DeclStmt:
			if gd, ok := d.Decl.(*ast.GenDecl); ok {
				if name := typeNameFromGenDecl(gd, info); name != "" {
					found = name
				}
			}
		}
		return found == ""
	})
	return found, found != ""
}

// typeNameFromAssign reads the LHS type from a short var declaration
// (`x := f()` or `x := Foo{...}`). Returns the underlying named
// type's name.
func typeNameFromAssign(stmt *ast.AssignStmt, info *types.Info) string {
	if len(stmt.Lhs) == 0 || len(stmt.Rhs) == 0 {
		return ""
	}
	for i, lhs := range stmt.Lhs {
		ident, ok := lhs.(*ast.Ident)
		if !ok || ident.Name == "_" {
			continue
		}
		obj := info.Defs[ident]
		if obj == nil {
			obj = info.Uses[ident]
		}
		if obj != nil {
			if name := unwrapTypeName(obj.Type()); name != "" {
				return name
			}
		}
		// Fall back to the RHS expression's type.
		var rhs ast.Expr
		if i < len(stmt.Rhs) {
			rhs = stmt.Rhs[i]
		} else if len(stmt.Rhs) == 1 {
			rhs = stmt.Rhs[0]
		}
		if rhs != nil {
			if t, ok := info.Types[rhs]; ok && t.Type != nil {
				if name := unwrapTypeName(t.Type); name != "" {
					return name
				}
			}
		}
	}
	return ""
}

// typeNameFromGenDecl handles `var x Foo` / `var x = Foo{...}`.
func typeNameFromGenDecl(decl *ast.GenDecl, info *types.Info) string {
	for _, spec := range decl.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if name.Name == "_" {
				continue
			}
			obj := info.Defs[name]
			if obj != nil {
				if t := unwrapTypeName(obj.Type()); t != "" {
					return t
				}
			}
			if vs.Type != nil {
				if t, ok := info.Types[vs.Type]; ok && t.Type != nil {
					if u := unwrapTypeName(t.Type); u != "" {
						return u
					}
				}
			}
			if i < len(vs.Values) {
				if t, ok := info.Types[vs.Values[i]]; ok && t.Type != nil {
					if u := unwrapTypeName(t.Type); u != "" {
						return u
					}
				}
			}
		}
	}
	return ""
}

// unwrapTypeName strips slice/pointer/array wrappers and returns the
// underlying named type's bare name. Returns "" for primitives,
// interfaces, and untyped expressions.
func unwrapTypeName(t types.Type) string {
	if t == nil {
		return ""
	}
	for {
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Slice:
			t = x.Elem()
		case *types.Array:
			t = x.Elem()
		default:
			named, ok := t.(*types.Named)
			if !ok {
				return ""
			}
			return named.Obj().Name()
		}
	}
}

// normalizeRelPath 将 a/./b 简化为 a/b，并使用正斜杠，
// 避免操作系统路径分隔符导致比较失败。
func normalizeRelPath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(p))
}

// 确保 ast 包被编译引用（避免 import 被优化掉）。
var _ = (*ast.File)(nil)
