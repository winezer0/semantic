# tstypes — 基于 tree-sitter 的进程内 AST 语义分析引擎

## 概述

`tstypes` 是一个**进程内、零外部依赖**的语义分析引擎。它利用 [tree-sitter](https://tree-sitter.github.io/) 语法树对源码进行作用域分析和类型推导，为图存储中的符号节点补充关联边和语义元数据。

### 定位

- **补充型（Supplemental）语义服务**：不竞争 LSP/SCIP/Go 编译器级主处理器，在主处理器执行完成后追加运行
- **AST 置信度**：生成的关联边标记为 `OriginASTResolved`（置信度 0.95），刻意低于编译器级的 1.0
- **宁可缺失，绝不错误**：无法唯一确定的类型歧义直接跳过，不模糊猜测

### 支持的语言

| 语言 | 适配文件 | 状态 |
|------|---------|------|
| Java | `lang/java/java.go` | ✅ |
| Python | `lang/python/python.go` | ✅ |
| Ruby | `lang/ruby/ruby.go` | ✅ |
| Rust | `lang/rust/rust.go` | ✅ |
| TypeScript / JavaScript | `lang/typescript/typescript.go` | ✅ |
| C# | `lang/csharp/csharp.go` | ✅ |
| PHP | `lang/php/php.go` | ✅ |

---

## 架构总览

```
┌─────────────────────────────────────────────────────────────────┐
│ 源码文件 → scan.go 筛选 → analyzeFile(tree-sitter 解析)        │
│     → binder.go (AST 遍历 + 作用域维护 + 类型推导)              │
│     → fileFacts (解析结果)                                      │
│     → applier (串行写入):                                       │
│       阶段1: applySuper  → 继承/实现边                          │
│       阶段2: applyMeta   → 语义元数据                           │
│       阶段3: applyCall   → 调用关联边                           │
│     → 图存储                                                    │
└─────────────────────────────────────────────────────────────────┘
```

### 两阶段设计

| 阶段 | 组件 | 并发模型 | 职责 |
|------|------|---------|------|
| **解析** | binder (binder.go) | 多协程并发 | 遍历 AST，维护作用域，提取事实（fileFacts） |
| **写入** | applier (apply.go) | 单协程串行 | 将事实匹配到图节点，生成/更新边 |

---

## 核心概念

### LangSpec — 语言适配契约

每种语言通过 `langspec.LangSpec` 结构体描述自身的语法特性。详见 [`LANGSPEC-ANALYSIS.md`](./LANGSPEC-ANALYSIS.md)。

### 轻度单赋值规则

binder 维护作用域链，对变量绑定实施"轻度单赋值"：首次绑定有效，冲突赋值标记为 `poisoned`（污染），污染后不再用于类型推导。

---

## 文件结构

| 文件 | 行数 | 职责 |
|------|------|------|
| `doc.go` | 12 | 包文档 |
| `facts.go` | 53 | 数据契约：`fileFacts`/`callFact`/`superFact`/`metaFact` |
| `scope.go` | 81 | 作用域环境：`scopeEnv`/`bindingState` |
| `binder.go` | 259 | AST 遍历绑定器 |
| `scan.go` | 86 | 文件扫描与解析调度 |
| `edge.go` | 117 | 边来源可信度管理 |
| `resolve.go` | 201 | 类型与方法解析 |
| `apply.go` | 292 | applier 编排与边落地 |
| `enrich.go` | 32 | 共享富化流程 |
| `provider.go` | 171 | Provider 接口实现 |
| `provider_default.go` | 71 | 默认配置与工厂 |

### 子包

| 子包 | 路径 | 职责 |
|------|------|------|
| `langspec` | `langspec/` | 共享类型定义与 AST 辅助函数 |
| `lang/java` | `lang/java/` | Java 语言适配 |
| `lang/python` | `lang/python/` | Python 语言适配 |
| `lang/ruby` | `lang/ruby/` | Ruby 语言适配 |
| `lang/rust` | `lang/rust/` | Rust 语言适配 |
| `lang/typescript` | `lang/typescript/` | TypeScript/JavaScript 适配 |
| `lang/csharp` | `lang/csharp/` | C# 语言适配 |
| `lang/php` | `lang/php/` | PHP 语言适配 |

---

## 如何使用

### 注册 Provider

```go
import (
    "github.com/zzet/gortex/internal/semantic/tstypes"
    "github.com/zzet/gortex/internal/semantic/semmgr"
    "go.uber.org/zap"
)
logger := zap.NewNop()
mgr := semmgr.NewManager(...)

// 方式一：默认配置注册全部语言
for _, p := range tstypes.DefaultProviders(logger) {
    mgr.RegisterProvider(p)
}

// 方式二：通过配置工厂创建（可禁用特定语言）
cfg := &semtypes.TSTypesProviderConfig{
    ProviderConfigEntry: semtypes.ProviderConfigEntry{
        Name: "java-types", Priority: 1, Enabled: true,
    },
    Languages: []string{"java"},
}
if p := tstypes.NewProviderFromConfig(cfg, logger); p != nil {
    mgr.RegisterProvider(p)
}

// 方式三：直接创建单语言 Provider
import "github.com/zzet/gortex/internal/semantic/tstypes/lang/java"
p := tstypes.NewProvider(java.JavaSpec(), logger)
mgr.RegisterProvider(p)
```

### 手动触发富化

```go
// 全仓库富化
result, err := provider.EnrichRepo(graph, pkgName, repoRoot)

// 增量单文件富化
result, err := provider.EnrichFile(graph, repoRoot, filePath)
```

### 配置项说明

通过 `TSTypesProviderConfig` 可控制每种语言的启用状态：

```json
{
  "semantic": {
    "providers": [
      {"name": "java-types",       "priority": 1, "enabled": true},
      {"name": "python-types",     "priority": 1, "enabled": true},
      {"name": "ruby-types",       "priority": 1, "enabled": true},
      {"name": "rust-types",       "priority": 1, "enabled": true},
      {"name": "typescript-types", "priority": 1, "enabled": true},
      {"name": "csharp-types",     "priority": 1, "enabled": true},
      {"name": "php-types",        "priority": 1, "enabled": true}
    ]
  }
}
```

设置 `"enabled": false` 可关闭指定语言的 tree-sitter 语义补充。Go 语言由 `goanalysis` 包提供编译器级处理，不在 tstypes 列表中。

### 默认配置（代码形式）

`DefaultConfigs()` 返回所有受支持语言的默认配置条目：

```go
for _, cfg := range tstypes.DefaultConfigs() {
    // cfg.Name    如 "java-types"
    // cfg.Enabled  默认 true
    // cfg.Priority 默认 1
    // cfg.Languages 如 ["java"]
}
```

---

## 设计原则

1. **宁可缺失，绝不错误**：歧义时跳过，不生成错误边
2. **解析/写入分离**：解析纯函数式（并发安全），写入串行化
3. **AST 置信度 < 编译器置信度**：不覆盖 LSP/Go 索引的高可信边
4. **轻度单赋值**：冲突标记为污染而非覆盖

---

## 扩展新语言

详见 [`EXTENSION-GUIDE.md`](./EXTENSION-GUIDE.md)，包含完整的 7 步流程和 15 个 LangSpec 字段实现示例。
