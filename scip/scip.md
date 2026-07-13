# SCIP 语义分析包

## 概述

`scip` 包负责：执行外部 SCIP 索引器工具、解析生成的索引文件、将语义数据（符号定义、引用关系、类型信息等）映射到 Gortex 全局代码关系图中。

## 架构

### 包结构

```
internal/semantic/scip/          # Provider 主包
    provider.go                  # Provider 结构体定义、生命周期方法
    types.go                     # SCIP 类型重导出（别名到 scipclient）
    decode.go                    # 已移除 → 逻辑移至 scipclient
    provider_default.go          # 默认配置 + 工厂方法
    provider_enrich.go           # Enrich 主流水线 + SCIP→Gortex 映射

internal/semantic/scipclient/    # SCIP 协议客户端包
    types.go                     # SCIPIndex/Document/Occurrence/SymbolInfo 数据结构
    decode.go                    # Protobuf 解码器 + ParseSCIPFile

internal/semantic/scip/          # 测试文件
    provider_test.go             # 集成测试（4 个用例）
    extract_test.go              # extractSymbolName / extractTypeFromDocs 测试
    encode_test.go               # Protobuf 编码辅助函数
```

### 数据流

```
外部 SCIP 索引器 (scip-go | scip-dotnet | scip-typescript)
    ↓ index.scip (protobuf 或 JSON 格式)
scipclient.ParseSCIPFile() / DecodeSCIPProtobuf()
    ↓ SCIPIndex (内存结构)
Provider.enrichFromIndex()
    ↓ 边/节点写入
Gortex 代码关系图 (graph_store.Store)
```

### Provider 生命周期

```go
p := scip.NewProvider("scip-go", nil, []string{"go"}, 120, logger)
// 可选：开启仅定义快速模式（适合 C# 覆盖率场景）
p.WithDefinitionsOnly()

result, err := p.Enrich(g, repoRoot)  // 执行索引 + 解析 + 写入
```

## 支持的 SCIP 索引器

| 索引器 | 语言 | 仓库 | 安装方式 |
|--------|------|------|---------|
| `scip-go` | Go | [scip-code/scip-go](https://github.com/scip-code/scip-go) | `go install` |
| `scip-typescript` | TypeScript, JavaScript, Vue | [sourcegraph/scip-typescript](https://github.com/sourcegraph/scip-typescript) | `npm install -g @sourcegraph/scip-typescript` |
| `scip-python` | Python | [sourcegraph/scip-python](https://github.com/sourcegraph/scip-python) | `npm install -g scip-python-plus` |
| `scip-java` | Java, Scala, Kotlin | [sourcegraph/scip-java](https://github.com/sourcegraph/scip-java) | Docker / Coursier |
| `scip-dotnet` | C#, Visual Basic | [sourcegraph/scip-dotnet](https://github.com/sourcegraph/scip-dotnet) | Releases / Docker |
| `scip-ruby` | Ruby | [sourcegraph/scip-ruby](https://github.com/sourcegraph/scip-ruby) | Releases / gem |
| `scip-clang` | C, C++ | [sourcegraph/scip-clang](https://github.com/sourcegraph/scip-clang) | Releases 下载 |
| `rust-analyzer` (scip) | Rust | [rust-lang/rust-analyzer](https://github.com/rust-lang/rust-analyzer) | `rustup component add rust-analyzer` |
| `scip-dart` | Dart | [Workiva/scip-dart](https://github.com/Workiva/scip-dart) | `dart pub global activate scip_dart` |
| `scip-php` | PHP | [davidrjenni/scip-php](https://github.com/davidrjenni/scip-php) | Releases 下载 |

> 详细安装步骤见 [scip下载指导.md](../scip下载指导.md)。

## 关键功能

### enrichFromIndex 五阶段映射

1. **SymbolMap 构建** — 扫描代码图，建立 SCIP 符号→Gortex 节点 ID 的映射表
2. **定义覆盖检测** — 用 SCIP definition occurrence 标记节点已由编译器覆盖
3. **引用边确认** — 用 SCIP reference occurrence 确认/升级 INFERRED 边的置信度
4. **类型关联** — 将 SCIP SymbolInformation.documentation 中的类型签名附加到节点
5. **接口实现关系** — 将 SCIP Relationship.is_implementation 映射为 EdgeImplements

### DefinitionsOnly 模式

用于 C#/.NET 覆盖率辅助场景：仅导入符号定义（SymbolMap + 覆盖统计），跳过引用边构建，大幅降低索引耗时。

## 与 scipclient 包的分工

| 职责 | 所属包 |
|------|--------|
| SCIP 数据结构定义 | `scipclient` |
| Protobuf 二进制解码 | `scipclient` |
| SCIP 文件解析（JSON + 二进制） | `scipclient` |
| 外部索引器执行（exec.Command） | `scip` |
| Index→Gortex 图映射 | `scip` |
| EnrichAll 接口实现 | `scip` |
