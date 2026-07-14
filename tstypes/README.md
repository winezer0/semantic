# tstypes — 基于 tree-sitter 的进程内 AST 语义分析引擎

## 概述

`tstypes` 是一个**进程内、零外部依赖**的语义分析引擎。它利用 [tree-sitter](https://tree-sitter.github.io/) 语法树对源码进行作用域分析和类型推导，为图存储中的符号节点补充关联边和语义元数据。

### 定位

- **补充型（Supplemental）语义服务**：不竞争 LSP/SCIP/Go 编译器级主处理器，在主处理器执行完成后追加运行
- **AST 置信度**：生成的关联边标记为 `OriginASTResolved`（置信度 0.9），刻意低于编译器级的 1.0
- **宁可缺失，绝不错误**：无法唯一确定的类型歧义直接跳过，不模糊猜测

### 支持的语言

| 语言 | 适配文件 | 状态 |
|------|---------|------|
| Java | `lang/java/` | ✅ |
| Python | `lang/python/` | ✅ |
| Ruby | `lang/ruby/` | ✅ |
| Rust | `lang/rust/` | ✅ |
| TypeScript / JavaScript | `lang/typescript/` | ✅ |
| C# | `lang/csharp/` | ✅ |
| Go | `lang/golang/` | ✅ |
| Kotlin | `lang/kotlin/` | ✅ |
| Swift | `lang/swift/` | ✅ |
| Dart | `lang/dart/` | ✅ |
| PHP | `lang/php/` | ✅ |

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
| **解析** | binder (`binder.go`) | 多协程并发 | 遍历 AST，维护作用域，提取事实（fileFacts） |
| **写入** | applier (`apply.go`) | 单协程串行 | 将事实匹配到图节点，生成/更新边 |

---

## 核心概念

### LangSpec — 语言适配契约

每种语言通过 `langspec.LangSpec` 结构体描述自身的语法特性，包括节点类型识别、作用域规则、类型提取方式等。

### 轻度单赋值规则

binder 维护作用域链，对变量绑定实施"轻度单赋值"：首次绑定有效，冲突赋值标记为 `poisoned`（污染），污染后不再用于类型推导。

---

## 文件结构

### 核心文件

| 文件 | 职责 |
|------|------|
| `facts.go` | 数据契约：`fileFacts` / `callFact` / `superFact` / `metaFact` |
| `scope.go` | 作用域环境：`scopeEnv` / `bindingState` |
| `binder.go` | AST 遍历绑定器 |
| `scan.go` | 文件扫描与解析调度 |
| `resolve.go` | 类型与方法解析 |
| `edge.go` | 边来源可信度管理 |
| `index.go` | 单文件视图索引（应用阶段匹配事实与图节点） |
| `apply.go` | applier 编排与边落地 |
| `enrich.go` | 共享富化流程 |
| `provider.go` | Provider 接口实现 |
| `provider_default.go` | 默认配置与工厂 |

### 测试文件

| 文件 | 职责 |
|------|------|
| `csharp_test.go` | C# 语言测试 |
| `fixes_multirepo_test.go` | 多仓库修复测试 |
| `fixes_test.go` | 修复回归测试 |
| `harness_test.go` | 测试 harness |
| `java_test.go` | Java 语言测试 |
| `python_test.go` | Python 语言测试 |
| `ruby_test.go` | Ruby 语言测试 |
| `rust_test.go` | Rust 语言测试 |
| `typescript_test.go` | TypeScript 语言测试 |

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
| `lang/golang` | `lang/golang/` | Go 语言适配 |
| `lang/kotlin` | `lang/kotlin/` | Kotlin 语言适配 |
| `lang/swift` | `lang/swift/` | Swift 语言适配 |
| `lang/dart` | `lang/dart/` | Dart 语言适配 |
| `lang/php` | `lang/php/` | PHP 语言适配 |

---

## 如何使用

### 注册 Provider

```go
import (
    "github.com/winezer0/semantic/tstypes"
    "github.com/winezer0/semantic/semmgr"
    "go.uber.org/zap"
)

logger := zap.NewNop()
mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)

// 方式一：通过 RegisterBuiltinProviders 自动注册（推荐）
// 内部已包含所有 tstypes 语言，无需手动操作
mgr.RegisterBuiltinProviders()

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
import "github.com/winezer0/semantic/tstypes/lang/java"
p := tstypes.NewProvider(java.JavaSpec(), logger)
mgr.RegisterProvider(p)
```

### 手动触发富化

```go
// 全仓库富化（通过 Manager 调度）
results, err := mgr.EnrichAll(graph, roots)

// 直接调用 Provider 全量富化
result, err := provider.Enrich(graph, repoRoot)
// 内部调用 EnrichRepo(graph, "", repoRoot)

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
      {"name": "go-types",         "priority": 1, "enabled": true},
      {"name": "kotlin-types",     "priority": 1, "enabled": true},
      {"name": "swift-types",      "priority": 1, "enabled": true},
      {"name": "dart-types",       "priority": 1, "enabled": true},
      {"name": "php-types",        "priority": 1, "enabled": true}
    ]
  }
}
```

设置 `"enabled": false` 可关闭指定语言的 tree-sitter 语义补充。

### 默认配置（代码形式）

`DefaultConfigs()` 返回所有受支持语言的默认配置条目：

```go
for _, cfg := range tstypes.DefaultConfigs() {
    // cfg.Name      如 "java-types"
    // cfg.Enabled    默认 true
    // cfg.Priority   默认 1
    // cfg.Languages  如 ["java"]
}
```

---

## 设计原则

1. **宁可缺失，绝不错误**：歧义时跳过，不生成错误边
2. **解析/写入分离**：解析纯函数式（并发安全），写入串行化
3. **AST 置信度 < 编译器置信度**：不覆盖 LSP/Go 编译器的高可信边
4. **轻度单赋值**：冲突标记为污染而非覆盖
