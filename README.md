# semantic

代码语义增强层 — 为 tree-sitter 语法树索引提供高精度语义信息补充。

## 概述

`semantic` 包是代码语义增强层。在 tree-sitter 完成语法解析并构建初始代码关系图（节点 + 边）之后，语义增强层通过多种精度的分析后端，为图中的节点补充语义元数据、确认/新增引用关联边、删除误报边。

核心能力：

- **边置信度提升** — 将低置信度边标记为 EXTRACTED（编译器/LSP 级别可信）
- **缺失引用补全** — 发现并添加 tree-sitter 无法确定的跨文件调用、类型引用等关系
- **接口实现关系** — 识别 implements / extends 等 OOP 关系
- **语义类型标注** — 为节点补充 `semantic_type` 等元数据
- **增量更新** — 支持单文件变更后的增量语义增强

## 架构设计

### 整体架构

```
┌─────────────────────────────────────────────────────────┐
│                       调用方                             │
│                         │                                │
│                         ▼                                │
│  ┌──────────────────────────────────────────────────┐   │
│  │              semmgr.Manager                       │   │
│  │  ┌─────────────────────────────────────────────┐ │   │
│  │  │  selectProviders() → 按语言选择最优 Provider │ │   │
│  │  │  EnrichAll() → 调度执行语义增强              │ │   │
│  │  └─────────────────────────────────────────────┘ │   │
│  └──────────────────────────────────────────────────┘   │
│          │           │           │           │           │
│          ▼           ▼           ▼           ▼           │
│     Layer 1      Layer 2     Layer 3     Layer 4        │
│    TSTypes     GoAnalysis     SCIP        LSP          │
│  (进程内AST)  (编译器级)   (离线索引)  (在线服务)       │
│                                                         │
│   补充型 Provider ─── 所有主 Provider 执行完后追加执行     │
└─────────────────────────────────────────────────────────┘
```

### 四层 Provider 体系

语义增强采用分层设计，按精度从低到高排列：

| 层级 | 包 | 类型 | 精度 | 依赖 |
|------|-----|------|------|------|
| Layer 1 | `tstypes` | 进程内 AST 解析 | AST 级 | 无外部依赖 |
| Layer 2 | `goanalysis` | Go 编译器级 | 编译器级 | Go 工具链 |
| Layer 3 | `scip` | SCIP 离线索引 | 编译器级 | scip-* 二进制 |
| Layer 4 | `lspprovider` | LSP 在线查询 | 编译器级 | LSP 服务二进制 |

**调度规则：**

1. 每种语言只选择最高优先级的可用 Provider 执行
2. 同语言多个 Provider 按配置优先级竞争，胜出者执行
3. TSTypes 标记为 **Supplemental（补充型）**，在所有主 Provider 执行完后追加执行
4. 补充型 Provider 生成的边为 AST 可信度，不会覆盖已有的高可信关系

### 模块结构

```
semantic/
├── semtypes/          # 核心类型定义
│   ├── provider.go         # Provider 接口定义
│   ├── types.go            # EnrichResult / ProviderStatus
│   ├── providerconfig.go   # 各类 Provider 配置结构体
│   └── healthcheckspec.go  # 健康检查配置
├── semmgr/            # 语义管理器（调度核心）
│   ├── manager.go          # Manager 定义 / 注册 / 配置
│   └── manager_enrich.go   # EnrichAll 调度逻辑
├── tstypes/           # 进程内 AST 类型解析器（Layer 1）
│   ├── provider.go         # Provider 实现 / 多协程并发解析
│   ├── provider_default.go # 默认语言配置 / LangSpec 注册表
│   └── lang/               # 各语言 LangSpec 实现
│       ├── java/           # Java
│       ├── python/         # Python
│       ├── typescript/     # TypeScript/JavaScript
│       ├── csharp/         # C#
│       ├── go/             # Go
│       ├── rust/           # Rust
│       ├── swift/          # Swift
│       ├── kotlin/         # Kotlin
│       ├── ruby/           # Ruby
│       ├── dart/           # Dart
│       └── php/            # PHP
├── goanalysis/        # Go 编译器级分析（Layer 2）
│   ├── provider.go         # Provider 实现 / go/packages 加载
│   └── provider_default.go # 默认配置
├── scip/              # SCIP 离线索引器（Layer 3）
│   ├── provider.go         # Provider 实现 / 索引执行
│   ├── provider_enrich.go  # SCIP 索引 → 图存储映射
│   ├── provider_default.go # 默认配置
│   ├── scipclient/         # SCIP 索引文件解析
│   └── scipstrategy/       # 索引策略
├── lspprovider/       # LSP 在线语义服务（Layer 4）
│   ├── provider_types.go   # Provider 定义 / 客户端管理
│   ├── provider_enrich.go  # 多阶段语义增强引擎
│   ├── provider_default.go # 默认配置
│   └── provider_router.go  # LSP 服务路由
├── lspclient/         # LSP JSON-RPC 客户端
├── lspresolver/       # LSP 符号解析辅助
├── lspstrategy/       # LSP 请求策略
├── lspuri/            # LSP URI 映射
├── enrich/            # 图存储增强操作封装
│   ├── enricher.go         # ConfirmEdge / AddSemanticEdge / RefuteEdge
│   ├── matcher.go          # 节点/边匹配工具
│   └── scored_claim.go     # 置信度评分
├── health/            # Provider 健康检查
│   ├── healthcheck.go      # 健康检查执行器
│   ├── cmdcheck/           # 命令级检查
│   └── lspcheck/           # LSP 级检查
└── symbolmap/         # 符号映射表
```

### Provider 接口

所有语义 Provider 必须实现 `semtypes.Provider` 接口：

```go
type Provider interface {
    Name() string              // 服务标识，如 "scip-go"、"go-typecheck"、"gopls"
    Languages() []string       // 支持的语言列表，如 ["go"]
    Available() bool           // 快速可用性检查（二进制是否在 PATH）
    HealthCheck() error        // 深度可用性检测（实际验证运行环境）
    Enrich(g Store, repoRoot string) (*EnrichResult, error)        // 全量语义增强
    EnrichFile(g Store, repoRoot string, filePath string) (*EnrichResult, error)  // 增量语义增强
    Close() error              // 释放资源
}
```

### 调度流程

```
EnrichAll(graph, roots)
  │
  ├─ 1. selectProviders()  →  按语言分组，每种语言选最优 Provider
  │
  ├─ 2. 遍历执行主 Provider（语言优先级竞争胜出者）
  │     └─ runEnrichForProvider()  →  provider.Enrich()
  │
  ├─ 3. 执行补充型 Provider（Supplemental）
  │     └─ tstypes 系列 — AST 精度，不覆盖高可信边
  │
  └─ 4. 返回 []*EnrichResult（每个 Provider 的执行统计）
```

### 边可信度体系

| 可信度标签 | 来源 | 说明 |
|-----------|------|------|
| `EXTRACTED` | 编译器 / LSP | 最高可信度，由语义精准提取 |
| `OriginLSPResolved` | LSP 直接解析 | 普通符号引用（调用、引用） |
| `OriginLSPDispatch` | LSP 分发解析 | 接口实现、方法重写等间接关系 |
| `OriginASTResolved` | tree-sitter AST | 进程内 AST 解析器生成 |

## 使用方式

### 基础用法

```go
package main

import (
    "log/slog"
    "github.com/winezer0/semantic/semmgr"
    "github.com/winezer0/parser/memstore"
)

func main() {
    logger := slog.Default()

    // 1. 创建管理器（使用默认配置）
    mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)

    // 2. 注册所有内置 Provider
    mgr.RegisterBuiltinProviders()

    // 3. 准备图存储和仓库根目录
    g := memstore.New()
    roots := map[string]string{"": "/path/to/repo"}

    // 4. 执行语义增强
    results, err := mgr.EnrichAll(g, roots)
    if err != nil {
        logger.Error("semantic enrichment failed", slog.Any("error", err))
    }

    // 5. 查看结果
    for _, r := range results {
        logger.Info("增强完成",
            slog.String("provider", r.Provider),
            slog.Int("edges_added", r.EdgesAdded),
            slog.Int("edges_confirmed", r.EdgesConfirmed),
            slog.Int("nodes_enriched", r.NodesEnriched),
            slog.Float64("coverage", r.CoveragePercent),
        )
    }

    // 6. 清理资源
    mgr.Close()
}
```

### 自定义配置

```go
import "github.com/winezer0/semantic/semtypes"

// 在 DefaultConfig 基础上覆盖
cfg := semmgr.DefaultConfig()
cfg.TimeoutSeconds = 300

// 禁用特定 LSP
for i := range cfg.LSP {
    if cfg.LSP[i].Name == "rust-analyzer" {
        cfg.LSP[i].Enabled = false
    }
}

mgr := semmgr.NewManager(cfg, logger)
mgr.RegisterBuiltinProviders()
```

### 单独使用某个 Provider

```go
import (
    "github.com/winezer0/semantic/goanalysis"
    "log/slog"
)

func main() {
    logger := slog.Default()

    // Go 编译器级分析
    p := goanalysis.NewProvider(false, logger)
    result, err := p.Enrich(graphStore, "/path/to/go/repo")
    // handle result...
}
```

### 健康检查与状态查询

```go
// 查看各 Provider 可用性状态
stats := mgr.Stats()
for _, s := range stats {
    fmt.Printf("%s (%s): %s\n", s.Name, s.Language, s.Status)
    // Status: "unchecked" / "ready" / "unavailable" / "error"
}
```

注册 Provider 只检查能否发现命令或有效的外部连接配置，状态为 `unchecked`。Manager 在任务语言匹配、需要使用该 Provider 时才执行深度探测。同一配置、命令、参数、环境和工作区的并发探测会合并；成功缓存五分钟，失败一秒后可重试。配置调整后可调用 `InvalidateHealth()` 主动失效。

自行启动的 LSP、命令健康检查和 cargo 预检统一由 processkit 管理进程树。临时检查在回收结束或明确报告清理失败后返回；执行期限与清理期限独立。外部连接只断开本方连接，不发送终止服务的 shutdown/exit。当前交互式 processkit API 通过相邻源码和 go.mod 本地 replace 引入，独立分发前需要发布相应 processkit 版本。

## 依赖要求

| Provider 层级 | 依赖 | 安装方式 |
|--------------|------|----------|
| TSTypes (L1) | 无 | 纯 Go 实现，开箱即用 |
| GoAnalysis (L2) | Go 工具链 | 安装 Go 1.21+ 并确保 `go` 在 PATH |
| SCIP (L3) | scip-* 二进制 | 如 `go install github.com/sourcegraph/scip-go@latest` |
| LSP (L4) | LSP 服务二进制 | 如 `gopls`、`rust-analyzer`、`typescript-language-server` 等 |

## 测试

```bash
# 运行全部测试
go test ./...

# 运行特定子包测试
go test ./semmgr/...
go test ./tstypes/...
go test ./goanalysis/...
go test ./scip/...
go test ./lspprovider/...

# 查看测试覆盖率
go test -cover ./...
```

## 相关模块

- **`github.com/winezer0/parser`** — tree-sitter 语法解析器，产出初始代码关系图
- **`github.com/winezer0/parser/memstore`** — 内存图存储实现，语义增强的数据交互层
