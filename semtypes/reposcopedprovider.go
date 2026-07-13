package semtypes

import (
	"github.com/winezer0/parser/memstore"
)

// RepoScopedProvider 可选扩展接口，Provider可选择性实现
// 实现该接口后，语义增强时会额外传入仓库前缀标识，搭配仓库根目录一起使用
// 多仓库后台场景说明：共享图数据库会存储所有仓库的文件节点，不同仓库可能存在完全相同的相对文件路径；
// 若服务仅靠文件路径筛选待处理节点会发生路径冲突，仓库前缀可以限定仅处理当前仓库，
// 不再依赖本地文件是否存在做区分（路径冲突会导致该方式失效）。
// Manager调度逻辑：
// 1. 服务实现此接口 → 调用 EnrichRepo 并传入仓库前缀（单仓库模式前缀为空字符串）
// 2. 未实现 → 降级调用基础接口 Enrich
type RepoScopedProvider interface {
	EnrichRepo(g memstore.Store, repoPrefix, repoRoot string) (*EnrichResult, error)
}
