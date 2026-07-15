# SCIP 离线索引语义分析包

## 概述

`scip` 包负责：执行外部 SCIP 索引器工具、解析生成的索引文件、将语义数据（符号定义、引用关系、类型信息等）映射到代码关系图中。

 SCIP（Sourcegraph Code Intelligence Protocol）是 Sourcegraph 定义的代码智能协议，通过离线批量索引提供跨文件的符号关系信息。

## 架构

### 包结构

```
scip/                              # Provider 主包
    provider.go                    # Provider 结构体定义、生命周期方法
    provider_default.go            # 默认配置 + 工厂方法
    provider_enrich.go             # Enrich 主流水线 + SCIP→图 四阶段映射
    enrich_utils.go                # 符号名提取、类型信息提取、外部节点管理
    external.go                    # SCIP 外部符号解析（包路径 + 符号名）

scipclient/                        # SCIP 协议客户端包
    types.go                       # SCIPIndex/Document/Occurrence/SymbolInfo 数据结构
    decode.go                      # Protobuf 二进制解码器 + ParseSCIPFile

scipstrategy/                      # SCIP 解析策略层
    strategy.go                    # 策略接口定义
    default.go                     # 默认策略实现
    go_strategy.go                 # Go 专用策略
```

### 数据流

```
外部 SCIP 索引器 (scip-go | scip-typescript | scip-java | ...)
    ↓ index.scip (protobuf 二进制 或 JSON 格式)
scipclient.ParseSCIPFile()         → 自动检测格式并解码
    ↓ SCIPIndex (内存结构)
Provider.enrichFromIndex()
    ↓ 四阶段流水线（符号映射 → 引用边 → 接口实现 → 类型元数据）
    ↓ 边/节点写入
代码图存储 (memstore.Store)
```

### Provider 生命周期

```go
import (
    "github.com/winezer0/semantic/scip"
    "go.uber.org/zap"
)

logger, _ := zap.NewDevelopment()

// 方式一：直接创建
p := scip.NewProvider("scip-go", nil, []string{"go"}, 120, logger)
result, err := p.Enrich(g, repoRoot)

// 方式二：开启仅定义快速模式
p := scip.NewProvider("scip-dotnet", []string{"index"}, []string{"csharp"}, 120, logger)
p.WithDefinitionsOnly()
result, err := p.Enrich(g, repoRoot)

// 方式三：通过配置工厂创建
cfg := &semtypes.SCIPProviderConfig{
    ProviderConfigEntry: semtypes.ProviderConfigEntry{
        Name: "scip-go", Priority: 2, Enabled: true,
    },
    Command: "scip-go", Languages: []string{"go"},
}
p := scip.NewProviderFromConfig(cfg, 120, logger)

// 方式四：通过 Manager 自动注册（推荐）
mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)
mgr.RegisterBuiltinProviders() // 内置 SCIP Provider 自动注册
```

### enrichFromIndex 四阶段映射

| 阶段 | 职责 | 输出 |
|------|------|------|
| **1. 符号映射** | 扫描定义 occurrence，建立 SCIP 符号→图节点 ID 映射表；处理外部符号（标准库/依赖包） | `symMap`（SymbolMap） |
| **2. 引用边** | 遍历引用 occurrence，通过策略层推断边类型，确认已有边或新增引用边 | `EdgesConfirmed` / `EdgesAdded` |
| **3. 接口实现** | 遍历 SymbolRelationship，发现 `is_implementation` 关系，生成 `EdgeImplements` | `EdgesConfirmed` / `EdgesAdded` |
| **4. 类型元数据** | 从符号 Documentation 中提取类型签名，写入节点 `semantic_type` Meta | `NodesEnriched` |

### 解析策略层（scipstrategy）

不同 SCIP 索引器的符号格式和角色标记存在差异。策略层通过 `Resolve(indexerName, lang)` 自动选择对应策略：

| 策略 | 文件 | 适用场景 |
|------|------|---------|
| 默认策略 | `default.go` | 通用 SCIP 索引器 |
| Go 策略 | `go_strategy.go` | scip-go（gomod 模块路径、Go 特有符号格式） |

策略接口提供：
- `ExpectedDefinitionKinds(symbol)` — 预期符号对应的节点类型
- `ExtractSymbolName(symbol)` — 符号名提取
- `InferEdgeKind(symbol, roles, targetKind)` — 边类型推断

---

## 支持的 SCIP 索引器

### 默认启用

| 索引器 | 语言 | 仓库 | 安装方式 |
|--------|------|------|---------|
| `scip-go` | Go | [scip-code/scip-go](https://github.com/scip-code/scip-go) | `go install` |
| `scip-typescript` | TypeScript, JavaScript, Vue | [sourcegraph/scip-typescript](https://github.com/sourcegraph/scip-typescript) | `npm install -g @sourcegraph/scip-typescript` |
| `scip-python` | Python | [sourcegraph/scip-python](https://github.com/sourcegraph/scip-python) | `npm install -g scip-python-plus` |
| `scip-java` | Java, Scala, Kotlin | [sourcegraph/scip-java](https://github.com/sourcegraph/scip-java) | Docker / Coursier |
| `scip-dotnet` | C#, Visual Basic | [sourcegraph/scip-dotnet](https://github.com/sourcegraph/scip-dotnet) | Release / Docker |

### 默认禁用（需手动启用）

| 索引器 | 语言 | 仓库 | 安装方式 |
|--------|------|------|---------|
| `scip-ruby` | Ruby | [sourcegraph/scip-ruby](https://github.com/sourcegraph/scip-ruby) | Release / gem |
| `scip-clang` | C, C++ | [sourcegraph/scip-clang](https://github.com/sourcegraph/scip-clang) | Releases 下载 |
| `rust-analyzer-scip` | Rust | [rust-lang/rust-analyzer](https://github.com/rust-lang/rust-analyzer) | `rustup component add rust-analyzer` |
| `scip-dart` | Dart | [Workiva/scip-dart](https://github.com/Workiva/scip-dart) | `dart pub global activate scip_dart` |
| `scip-php` | PHP | [davidrjenni/scip-php](https://github.com/davidrjenni/scip-php) | Releases 下载 |

---

## 关键功能

### DefinitionsOnly 模式

用于 C#/.NET 覆盖率辅助场景：仅导入符号定义（SymbolMap + 覆盖统计），跳过引用边构建，大幅降低索引耗时。

```go
p := scip.NewProvider("scip-dotnet", []string{"index"}, []string{"csharp"}, 120, logger)
p.WithDefinitionsOnly()
result, err := p.Enrich(g, repoRoot)
// result.SymbolsCovered / result.CoveragePercent 可用
// result.EdgesAdded == 0（跳过引用边阶段）
```

### 外部符号处理

SCIP 索引器会输出跨包引用的外部符号（如 Go 标准库、第三方依赖）。`external.go` 负责解析 SCIP 符号标识中的包路径和符号名，通过 `ensureExternalNode` 在图存储中创建外部依赖节点。

### 增量增强

当前 SCIP 不支持高效增量索引，`EnrichFile` 返回 `nil, nil`，即文件变更时需重新执行全量 Enrich。

---

## 依赖

| 组件                | 说明                                              |
|-------------------|-------------------------------------------------|
| 外部 SCIP 索引器       | 见上方安装方式表格                                       |
| `scipclient`      | 内置 Protobuf 解码器，无需 `google.golang.org/protobuf` |
| `langmeta/stdlib` | 标准库判断（依赖自 parser）                               |
| `scipstrategy`    | 内置策略层，按索引器自动选择                                  |
