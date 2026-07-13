# 各语言 LangSpec 实现分析与补充方案

> 最后更新：2026-06

## 一、当前支持语言

共 **11 种语言**，全部通过测试：

| # | 语言 | 适配文件 | TypeDeclTypes | FuncDeclTypes | Imports | ReturnType |
|:-:|:----:|---------|:-------------:|:-------------:|:-------:|:----------:|
| 1 | Java | `lang/java/java.go` | 3 | 2 | ✅ | ✅ |
| 2 | Python | `lang/python/python.go` | 1 | 1 | ✅ | ✅ |
| 3 | Ruby | `lang/ruby/ruby.go` | 2 | 2 | ❌ | ❌ |
| 4 | Rust | `lang/rust/rust.go` | **6** | 1 | ✅ | ✅ |
| 5 | TypeScript/JS | `lang/typescript/typescript.go` | **4** | **5** | ✅ | ✅ |
| 6 | C# | `lang/csharp/csharp.go` | 4 | 3 | ✅ | ✅ |
| 7 | PHP | `lang/php/php.go` | **4** | 1 | ✅ | ✅ |
| 8 | Kotlin | `lang/kotlin/kotlin.go` | 3 | 1 | ✅ | ✅ |
| 9 | Dart | `lang/dart/dart.go` | **3** | 1 | ✅ | ✅ |
| 10 | Swift | `lang/swift/swift.go` | 2 | 1 | ✅ | ✅ |
| 11 | Go | `lang/golang/golang.go` | 1 | **2** | ✅ | ✅ |

---

## 二、当前缺失详情

### 不可实现的缺失

| 缺失 | 语言 | 原因 |
|------|------|------|
| `ReturnType` nil | Ruby | tree-sitter-ruby 无结构化的类型注解节点 |
| `Imports` nil | Ruby | `require` 无法从路径推导常量名 |

### 可立即修复的缺失

| 缺失 | 语言 | 操作 | 工作量 |
|------|------|------|:------:|
| `enum_declaration` 未加入 TypeDeclTypes | C# | 加 1 行 | 1 分钟 |
| `enum_declaration` 未加入 TypeDeclTypes | TypeScript | 加 1 行 | 1 分钟 |

---

## 三、优化分析：原始 for 循环分布

通过 `ForEachNamedChild` 辅助函数可替换的原始 `for i < NamedChildCount()` 循环在各语言中的剩余数量：

| 语言 | 剩余原始循环 | 可替换数 | 说明 |
|:----:|:----------:|:--------:|------|
| Dart | **27** | ~20 | 新实现，大量手写遍历未使用辅助函数 |
| Kotlin | **18** | ~14 | 新实现，同上 |
| Swift | **16** | ~12 | 新实现，同上 |
| Go | **11** | ~8 | 新实现，同上 |
| PHP | 6 | ~3 | 部分为首次匹配模式不可替换 |
| C# | 4 | ~2 | 部分为 `ChildCount()` 匿名节点扫描 |
| TypeScript | 3 | ~1 | 2 处为 `ChildCount()` 匿名节点扫描 |
| Java | 2 | 0 | 均为反向扫描或 `ChildCount()` 不可替换 |
| Ruby | 1 | 0 | 反向扫描不可替换 |
| Python | 0 | 0 | 已全部使用 ForEachNamedChild |
| Rust | 0 | 0 | 已全部使用 ForEachNamedChild |

**可优化的语言**: Dart / Kotlin / Swift / Go — ✅ 已全部优化完成（2026-06）

### 文件大小

所有语言适配文件均在 400 行以内（最大 `dart.go` 364 行），无超限风险。

---

## 四、补充方案

### P1 — 高优先级（1 分钟可完成）

#### 1. C# 添加 `enum_declaration` 到 TypeDeclTypes

```go
TypeDeclTypes: map[string]bool{
    "enum_declaration": true,
    // ... 原有类型
},
```

`csharpFields` 按 `field_declaration` / `property_declaration` 过滤，`csharpSupertypes` 按 `interface_declaration` 判断，安全。

---

#### 2. TypeScript 添加 `enum_declaration` 到 TypeDeclTypes

```go
TypeDeclTypes: map[string]bool{
    "enum_declaration": true,
    // ... 原有类型
},
```

`tsFields` / `tsSupertypes` 已有类型过滤，安全。

---

### P2 — 中优先级

#### 3. Dart 使用 `ForEachNamedChild` 替换原始循环 ✅ 已完成

Dart 已替换约 10 处原始循环为 `langspec.ForEachNamedChild`，剩余为 first-match 或索引依赖模式不可替换。

---

#### 4. Kotlin 使用 `ForEachNamedChild` 替换原始循环 ✅ 已完成

Kotlin 已替换约 3 处原始循环（`ktParams`、`ktLocalBinding`、`ktImports`），剩余为 first-match 模式。

---

#### 5. Swift 使用 `ForEachNamedChild` 替换原始循环 ✅ 已完成

Swift 已替换约 4 处原始循环（`swiftFields`、`swiftParams`、`swiftLocalBinding` 等），剩余为 first-match 或 return 模式。

---

#### 6. Go 使用 `ForEachNamedChild` 替换原始循环 ✅ 已完成

Go 已替换约 4 处原始循环（`goFields` interface、`extractGoFields`、`goParams`、`goImports`），剩余为 first-match 模式。

---

### P3 — 低优先级

#### 7. 枚举常量/变体提取（旧版也未实现，已降级）

| 事项 | 影响语言 | 说明 |
|------|---------|------|
| Java 枚举常量提取（`enum_constant`） | Java | 需改 Fields |
| Rust 枚举变体提取（`enum_variant`） | Rust | 需改 Fields |
| PHP enum case 提取（`enumerator`） | PHP | 需改 Fields |

---

### 优先级总表

```
P1-1  C# enum_declaration 添加         1 分钟  枚举立即可见
P1-2  TypeScript enum_declaration 添加  1 分钟  枚举立即可见

P2-3  Dart ForEachNamedChild 优化      ✅ 已完成
P2-4  Kotlin ForEachNamedChild 优化    ✅ 已完成
P2-5  Swift ForEachNamedChild 优化     ✅ 已完成
P2-6  Go ForEachNamedChild 优化        ✅ 已完成

P3-7  枚举成员提取（Java/Rust/PHP）     ~3h     旧版也未实现
```

### 已关闭事项

| 事项 | 状态 | 说明 |
|------|:----:|------|
| C# Imports 实现 | ✅ | `csharpImports` + 单元测试 |
| TypeScript 类型别名 | ✅ | `type_alias_declaration` 已加入 |
| Rust 类型别名 | ✅ | `type_item` 已加入 |
| PHP trait/enum 声明 | ✅ | `trait_declaration` / `enum_declaration` 已加入 |
| 调用边合并优化 | ✅ | `!claimable` 改为 `break`，允许同行多边共存 |
| Ruby ReturnType/Imports | ❌ | 不可实现 |
| Kotlin/Dart/Swift/Go 语言支持 | ✅ | 全部 11 种语言核心回调已实现 |
| Dart/Swift 补充类型声明 | ✅ | Dart mixin/extension，Swift protocol 已加入 |
| Go 接口方法提取 | ✅ | `interface_type` → `method_elem` 已支持 |
| Dart/Kotlin/Swift/Go 代码风格统一 | ✅ | 使用 `ForEachNamedChild` 替换原始循环 |
