# goanalysis — Go 编译器级语义分析 Provider

## 概述

`goanalysis` 基于 Go 官方原生工具链 `go/packages + go/types` 实现**编译器级**语义分析 Provider，作为 `semantic.Provider` 标准实现接入全局语义调度管理器。核心目标是弥补 tree-sitter 轻量语法解析的精度不足，产出完整、可信的 Go 代码语义图数据。

### 定位

- **语言限定**：仅处理 Go 源码；对外标识 `go-types`
- **精度层级**：拥有编译器同等完整类型推导能力，生成的边/符号标记最高可信度 `EXTRACTED`
- **分层补充**：前置轻量解析只做粗粒度语法占位，本包把占位引用升级为真实实体节点，补齐隐式推导关系

---

## 核心架构

```
┌──────────────────────────────────────────────────────────────────┐
│                     Enrich(graph, repoRoot)                       │
│                           │                                       │
│                           ▼                                       │
│  ┌────────────────────────────────────────────────────────────┐  │
│  │  1. loadPackages(absRoot)                                  │  │
│  │     go/packages.Load(NeedName|Files|Imports|Deps|Types|    │  │
│  │                         TypesInfo|Syntax|Module)            │  │
│  │     → 缓存到 stashes[absRoot]（供 LookupTypeAtLine 复用）   │  │
│  └────────────────────────────────────────────────────────────┘  │
│  ┌────────────────────────────────────────────────────────────┐  │
│  │  2. Acquire ResolveMutex → 串行化图写入                    │  │
│  │                                                            │  │
│  │  Phase 1: mapDefinitions                                    │  │
│  │    遍历 types.Info.Defs → 文件+行号匹配图节点 → 建立映射     │  │
│  │                                                            │  │
│  │  Phase 2: processReferences                                 │  │
│  │    遍历 types.Info.Uses → 确认已有边 / 新增引用边            │  │
│  │    └→ 外部符号 → externalsAttribution.resolveSymbol         │  │
│  │       └→ 创建 ext::go:<pkg>::<name> 虚拟节点               │  │
│  │       └→ 升级旧解析器遗留的 Stub 占位边                     │  │
│  │                                                            │  │
│  │  Phase 3: enrichImplements + addMissingImplements           │  │
│  │    双重遍历接口/实体类型 → 自动检测 T/*T 隐式实现            │  │
│  │                                                            │  │
│  │  Phase 4: enrichNodeMetadata                                │  │
│  │    写入 semantic_type / return_type 元数据 → 批量落盘       │  │
│  └────────────────────────────────────────────────────────────┘  │
│                           │                                       │
│                           ▼                                       │
│              返回 EnrichResult 统计结果                            │
└──────────────────────────────────────────────────────────────────┘
```

---

## 五大核心功能模块

### 1. 全仓库包加载（loadPackages）

使用 `golang.org/x/tools/go/packages` 以完整模式加载仓库所有子包：

| 加载模式位 | 说明 |
|-----------|------|
| `NeedName / NeedFiles` | 包名与文件列表 |
| `NeedImports / NeedDeps` | 直接/传递依赖 |
| `NeedTypes / NeedTypesInfo` | 类型信息与标识符映射 |
| `NeedSyntax / NeedModule` | AST 语法树与模块信息 |

- 自动递归加载 `./...` 所有子包
- 过滤：仅保留带完整 `TypesInfo` 的包，编译出错包降级使用部分可用信息
- 缓存已加载状态到 `stashes[absRoot]`，供 `LookupTypeAtLine` 复用，避免重复加载

**LoadMode 分析深度：**

| 模式 | 耗时 | 能力 |
|------|------|------|
| `ModeTypeCheck` | ~5-10s | 类型信息 + 接口实现检测（默认） |
| `ModeCallGraph` | ~15-30s | SSA + VTA 调用图（最高精度） |

### 2. 本地源码符号绑定（Phase 1: mapDefinitions）

1. 遍历 `types.Info.Defs`，通过「文件+行号」精确匹配图中已存在的源码节点
2. 建立 `types.Object → 图节点 ID` 双向缓存映射
3. 统计仓库总 Go 符号数、已覆盖符号数，计算**语义覆盖率**

### 3. 引用调用边构建（Phase 2: processReferences，最核心）

区分**本地源码符号**与**外部依赖符号**两套逻辑：

- **本地符号**：直接复用 Phase 1 建立的映射，确认已有边或新增引用边
- **外部符号**（`externalsAttribution`）：
  - 自动创建 `ext::go:<importPath>::<name>` 虚拟节点，取代无实体的 `std::`/`dep::` 占位字符串
  - 自动生成 `EdgeDependsOnModule` 依赖边，绑定符号归属模块
  - 扫描并升级旧解析器遗留的 Stub 占位边，重定向到真实外部节点
- 根据 `types.Object` 自动区分边类型：函数调用 `EdgeCalls`、类型/变量/常量引用 `EdgeReferences`

### 4. 接口实现关系补全（Phase 3: implements）

Go duck typing 无显式实现声明，tree-sitter 完全无法识别。本包依靠完整类型系统补齐：

- `enrichImplements`：校验已有 `EdgeImplements` 边，将低可信度边升级为编译器高可信
- `addMissingImplements`：双重遍历所有接口 + 实体类型，自动检测 `T` / `*T` 隐式实现，批量新增缺失的接口实现边

### 5. 节点元数据增强 + 行号类型查询

- **元数据填充**（Phase 4）：写入 `semantic_type` 完整类型、函数专用 `return_type` 返回类型，批量落盘
- **`LookupTypeAtLine`**：供上层的约提取流水线使用，输入文件+行号，遍历 AST 推导该行变量的底层具名类型。自动剥离指针/切片/数组包装

---

## 外部符号归属机制

```
types.Object (外部符号)
    │
    ├─ resolveSymbol() → 查找或创建外部节点
    │     ├─ 标准库 → ext::go:stdlib::<name> + EdgeDependsOnModule → stdlib 模块节点
    │     └─ 第三方 → ext::go:<importPath>::<name> + EdgeDependsOnModule → 第三方模块节点
    │
    ├─ claimAndUpgradeStub() → 认领并升级旧 Stub 占位边
    │     ├─ 精确匹配：std::fmt::Println → ext::go:fmt::Println
    │     └─ 模糊匹配：行号 + 名称匹配（UNRS::*.Write → ext::go:os::File.Write）
    │
    └─ 新增/确认边写入图存储
```

---

## 文件结构

| 文件 | 职责 |
|------|------|
| `provider.go` | Provider 定义、工厂方法、`LookupTypeAtLine` AST 类型推导 |
| `provider_default.go` | 默认配置 + `NewProviderFromConfig` 工厂 |
| `provider_enrich.go` | Enrich 主流水线编排（4 Phase）、`loadPackages`、元数据增强 |
| `provider_enrich_helpers.go` | 辅助工具：`findContainingFunc`、`inferEdgeKindFromObj` 边类型推断 |
| `provider_implements.go` | `enrichImplements` + `addMissingImplements` 接口实现检测 |
| `externals.go` | `externalsAttribution` 外部符号管理（创建/缓存/统计） |
| `externals_node.go` | 外部符号节点 ID 生成、节点类型推断、虚拟文件路径 |
| `externals_stub.go` | 旧 Stub 占位边认领与升级（精确/模糊两轮匹配） |

---

## 对外接口

### 标准 Provider 接口

| 方法 | 说明 |
|------|------|
| `Name()` | 返回 `"go-types"` |
| `Languages()` | 返回 `["go"]` |
| `Available()` | 恒为 `true`（Go 工具链始终可用） |
| `HealthCheck()` | 执行 `go version` 验证工具链 |
| `Enrich(g, repoRoot)` | 全量语义增强（内部调用 `EnrichRepo`） |
| `EnrichFile(...)` | 暂未实现，返回 `nil, nil`（管理器防抖防止频繁重跑） |
| `Close()` | 空实现（无外部资源） |

### 扩展接口

| 方法 | 说明 |
|------|------|
| `EnrichRepo(g, repoPrefix, repoRoot)` | 多仓库感知的全量增强（限定图扫描范围） |
| `LookupTypeAtLine(filePath, line)` | 按行号查询变量类型名称（编译器级） |

### 工厂方法

```go
// 直接创建
p := goanalysis.NewProvider(goanalysis.ModeTypeCheck, false, logger)

// 通过配置创建
p := goanalysis.NewProviderFromConfig(cfg, logger)

// 默认配置
configs := goanalysis.DefaultConfigs()
// → [{Name: "go-types", Priority: 1, Mode: "typecheck", Languages: ["go"]}]
```

---

## 如何使用

### 通过 Manager 自动注册（推荐）

```go
import (
    "github.com/winezer0/semantic/semmgr"
    "go.uber.org/zap"
)

logger, _ := zap.NewDevelopment()
mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)
mgr.RegisterBuiltinProviders() // go-types Provider 自动注册

results, err := mgr.EnrichAll(graph, roots)
```

### 手动创建

```go
import (
    "github.com/winezer0/semantic/goanalysis"
    "go.uber.org/zap"
)

logger, _ := zap.NewDevelopment()

// 方式一：直接创建
p := goanalysis.NewProvider(goanalysis.ModeTypeCheck, false, logger)
result, err := p.Enrich(graph, "/path/to/go/repo")

// 方式二：通过配置创建
cfg := &semtypes.GoAnalysisProviderConfig{
    ProviderConfigEntry: semtypes.ProviderConfigEntry{
        Name: "go-types", Priority: 1, Enabled: true,
    },
    Languages: []string{"go"}, Mode: "typecheck",
}
p := goanalysis.NewProviderFromConfig(cfg, logger)
result, err := p.Enrich(graph, "/path/to/go/repo")
```

### 行号类型查询

```go
// Enrich 之后即可使用
typeName, ok := p.LookupTypeAtLine("path/to/file.go", 42)
if ok {
    fmt.Printf("Line 42 type: %s\n", typeName)
}
```

---

## 依赖

| 组件 | 说明 |
|------|------|
| Go 工具链 | `go` 必须在 PATH 中 |
| `golang.org/x/tools/go/packages` | 标准 Go 包加载器 |
| `go/types` | Go 编译器类型系统 |
| `health` 子包 | 健康检查执行器 |
| `enrich` 子包 | 图存储增强操作封装 |
| `symbolmap` 子包 | 符号映射表 |
