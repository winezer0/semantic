package semtypes

import (
	"github.com/winezer0/parser/memstore"
)

// Provider 语义解析服务标准接口
// 用于各类语言分析后端（SCIP、go/types、LSP服务等），为图数据库的节点、关联边补充高精度语义信息
type Provider interface {
	// Name 返回服务可读标识，例如 "scip-go"、"go-types"、"gopls"
	Name() string

	// Languages 返回当前服务支持的语言编码列表，例如 ["go"]
	Languages() []string

	// Available 判断当前服务是否可正常运行
	// 会检测外部依赖：对应二进制是否存在于PATH、go环境是否就绪等
	Available() bool

	// HealthCheck 深度可用性检测：实际尝试启动/验证 Provider 运行环境。
	// 与 Available() 仅检查二进制是否在 PATH 不同，HealthCheck 会
	// 实际尝试启动/验证 Provider 的运行环境（如 Java 版本、Go 工具链版本、索引器试运行等）。
	// 约束：HealthCheck 必须在 5 秒内返回，否则视为不可用。实现方应自行控制超时。
	// absRoot 为项目根目录路径，LSP Provider 用于项目配置文件验证（如 Cargo.toml/.csproj 是否存在）；
	// 非 LSP Provider 可忽略该参数。
	HealthCheck(absRoot string) error

	// Enrich 针对指定仓库根目录执行一次全量语义增强
	// 功能：提升关联边可信度、补充缺失引用关系、填充节点元数据Meta
	// 执行时机：tree-sitter语法树索引、基础解析流程完成之后
	Enrich(g memstore.Store, repoRoot string) (*EnrichResult, error)

	// EnrichFile 针对单个变更文件及其直接依赖执行增量语义增强
	// 文件监听模式下触发增量更新；若该服务不支持增量解析可返回nil结果
	EnrichFile(g memstore.Store, repoRoot string, filePath string) (*EnrichResult, error)

	// Close 释放服务持有的全部资源：后台常驻进程、临时文件、网络连接等
	Close() error
}
