package tstypes

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/parser/prequery"
	"github.com/winezer0/semantic/tstypes/langspec"
)

// maxFileBytes 用于在语义增强阶段拦截异常超大生成源码文件；
// 超过该阈值的文件会直接跳过，设计思路与索引器自身的文件大小拦截逻辑保持一致。
const maxFileBytes = 4 << 20

// astConfidence 标记本引擎新增/确认关联边的置信度。
// 该值刻意低于编译器级ConfirmEdge使用的1.0：基于tree-sitter的作用域分析仅依靠语法结构推导，未经过完整类型校验。
const astConfidence = 0.95

// extendsWalkDepth 限制向上遍历继承类链（EdgeExtends关联链路）查找父类方法的最大递归深度。
const extendsWalkDepth = 3

// fileRef 待分析的图文件节点，绑定其本地磁盘物理路径
type fileRef struct {
	node    *basetypes.Node
	absPath string
}

// languageFiles 根据语言配置筛选符合条件的图文件节点：
// 仅匹配指定仓库前缀 repoPrefix、归属repoRoot本地仓库目录、且语言在spec语言列表内的文件，同时文件必须真实存在于磁盘。
// repoPrefix 为空字符串时表示单仓库模式，不按仓库前缀过滤，所有匹配语言的节点均可参与富化。
func languageFiles(ctx context.Context, g memstore.ContextStore, spec *langspec.LangSpec, repoPrifix, repoRoot string) []fileRef {
	langs := make(map[string]bool, len(spec.Languages))
	for _, l := range spec.Languages {
		langs[l] = true
	}
	var out []fileRef
	for n := range memstore.MustReadNodesByKind(context.Background(), g, basetypes.KindFile) {
		if !langs[n.Language] {
			continue
		}
		// 多仓库模式：按 RepoPrefix 过滤，避免跨仓库路径冲突
		if repoPrifix != "" && n.RepoPrefix != repoPrifix {
			continue
		}
		ref, ok := fileRefFor(n, repoRoot)
		if !ok {
			continue
		}
		out = append(out, ref)
	}
	return out
}

// fileRefFor 将图中的文件节点映射为repoRoot下的本地绝对路径：
// 优先使用节点原始路径；若文件不存在，再尝试剥离RepoPrefix前缀（多仓库模式下RepoPrefix为仓库前缀，需剥离后得到真实相对路径）。
// 同时校验文件是否存在、是否为普通文件、大小是否未超限。
func fileRefFor(n *basetypes.Node, repoRoot string) (fileRef, bool) {
	// 第一优先：直接使用节点原始路径
	abs := filepath.Join(repoRoot, filepath.FromSlash(n.FilePath))
	if fi, err := os.Stat(abs); err == nil && !fi.IsDir() && fi.Size() <= maxFileBytes {
		return fileRef{node: n, absPath: abs}, true
	}
	// 第二优先：剥离RepoPrefix前缀后重试（多仓库模式）
	if n.RepoPrefix != "" {
		rel := strings.TrimPrefix(n.FilePath, n.RepoPrefix+"/")
		if rel != n.FilePath {
			abs = filepath.Join(repoRoot, filepath.FromSlash(rel))
			if fi, err := os.Stat(abs); err == nil && !fi.IsDir() && fi.Size() <= maxFileBytes {
				return fileRef{node: n, absPath: abs}, true
			}
		}
	}
	return fileRef{}, false
}

// analyzeFile 解析单个文件并执行绑定器遍历逻辑。
// 函数逻辑不修改图存储，无状态副作用，可安全并发多协程执行。
func analyzeFile(spec *langspec.LangSpec, ref fileRef) (*fileFacts, error) {
	src, err := os.ReadFile(ref.absPath)
	if err != nil {
		return nil, err
	}
	grammar := spec.GrammarFor(ref.node.FilePath)
	if grammar == nil {
		return nil, nil
	}
	tree, err := prequery.ParseFile(src, grammar)
	if err != nil {
		return nil, err
	}
	defer tree.Close()

	facts := &fileFacts{
		file: ref.node.FilePath,
		//pkgName:    ref.node.PkgName,
		repoPrefix: ref.node.RepoPrefix,
	}
	newBinder(spec, src, facts).run(tree.RootNode())
	return facts, nil
}
