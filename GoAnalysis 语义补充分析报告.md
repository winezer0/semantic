# GoAnalysis Provider 语义补充分析报告

## 概述

GoAnalysis Provider 是基于 Go 原生工具链（`go/packages`, `go/types`）的编译器级语义分析服务，专门针对 Go 语言代码库提供高精度语义补充。它是 Go 语言专属的主语义服务，提供比 LSP 更深层的类型信息和接口实现分析。

**核心文件**: `goanalysis/provider.go`, `goanalysis/provider_enrich.go`, `goanalysis/externals.go`, `goanalysis/provider_default.go`

---

## 分析模式

| 模式 | 说明 | 耗时 |
|------|------|------|
| `ModeTypeCheck` | 加载类型信息，解析类型和接口实现 | ~5-10s |
| `ModeCallGraph` | 加载 SSA 并构建 VTA 调用图 | ~15-30s |

默认使用 `ModeTypeCheck` 模式，通过配置可切换到 `ModeCallGraph`。

---

## 语义补充实现机制

### 1. 包加载与类型解析

**实现位置**: `provider_enrich.go:286-329`

**工作流程**:
1. 使用 `packages.Load` 加载仓库下所有 Go 包（模式 `./...`）
2. 请求模式包含：`NeedName`, `NeedFiles`, `NeedImports`, `NeedDeps`, `NeedTypes`, `NeedTypesInfo`, `NeedSyntax`, `NeedModule`
3. 过滤掉有错误的包（保留部分类型信息的包仍可使用）
4. 缓存加载结果供后续 `LookupTypeAtLine` 查询使用

**关键数据结构**:
- `pkg.TypesInfo`: 类型检查结果，包含 `Defs`（定义）和 `Uses`（使用）
- `pkg.Types`: 包的类型信息
- `pkg.Module`: 模块信息（区分标准库、模块缓存、主模块）

### 2. 符号映射构建 (Symbol Mapping)

**实现位置**: `provider_enrich.go:70-102`

**工作流程**:
1. 遍历所有加载包的 `TypesInfo.Defs`（定义符号）
2. 将 `types.Object` 与图中节点建立映射关系
3. 匹配策略：先按文件行号匹配，再按名称匹配
4. 构建 `objToNode` 映射表：`types.Object → Gortex 节点 ID`

### 3. 外部符号物化 (Externals Attribution)

**实现位置**: `externals.go:127-190`

**工作流程**:
1. 递归遍历所有加载包的 `pkg.Imports`，收集外部依赖信息
2. 对每个 `types.Object` 的 `Uses`，判断是否为外部符号
3. 为外部符号创建真实图节点（`ext::go:<importPath>::<name>`）
4. 为外部符号创建所属模块节点（`module::go:<path>@<version>`）
5. 生成 `EdgeDependsOnModule` 边归属模块

**外部符号分类**:
- **标准库**: `pkg.Module == nil` → 共享 `module::go:stdlib` 节点
- **模块缓存**: `pkg.Module != nil && !Main` → 独立模块节点
- **主模块**: `pkg.Module.Main` → 不物化，使用内部符号

**Stub 升级机制**:
1. 精确匹配: 查找 `std::`, `dep::`, `UNRS::extern::` 前缀的 stub 边
2. 模糊匹配: 按行号和尾部名称匹配 stub 边
3. 将 stub 边的目标重定向到新创建的外部符号节点

### 4. 引用关系处理

**实现位置**: `provider_enrich.go:131-210`

**工作流程**:
1. 遍历所有加载包的 `TypesInfo.Uses`（使用符号）
2. 查找包含使用位置的函数/方法节点（caller）
3. 查找使用符号对应的目标节点（target）
4. 内部符号: 直接使用 `objToNode` 映射
5. 外部符号: 通过 `externals.resolveSymbol` 获取或创建节点
6. 生成或确认关联边：

| 目标类型 | 边类型 |
|----------|--------|
| `*types.Func` | `EdgeCalls` |
| `*types.TypeName` | `EdgeReferences` |
| `*types.Var` | `EdgeReferences` |
| `*types.Const` | `EdgeReferences` |

### 5. 接口实现发现

**实现位置**: `provider_enrich.go:352-441`

**enrichImplements (确认已有边)**:
1. 收集所有接口类型节点
2. 遍历图中所有 `EdgeImplements` 边
3. 验证接口类型信息是否匹配
4. 匹配则提升置信度

**addMissingImplements (发现遗漏边)**:
1. 收集所有接口和具体类型
2. 对每个 (具体类型, 接口) 对检查 `types.Implements`
3. 同时检查 `T` 和 `*T` 两种形式
4. 不存在则新增 `EdgeImplements` 边

### 6. 节点元数据补充

**实现位置**: `provider_enrich.go:223-273`

**补充内容**:
- `semantic_type`: 通过 `types.TypeString` 获取完整类型签名
- `return_type`: 对函数类型获取返回值签名

**特殊处理**:
- 剥离指针/切片/数组包装器，获取底层命名类型
- 收集所有修改后的节点，最后批量写入图存储

---

## 类型查询能力 (LookupTypeAtLine)

**实现位置**: `provider.go:99-172`

**功能**: 在不重新加载包的情况下，查询指定文件指定行号的声明类型

**工作流程**:
1. 遍历所有缓存的仓库加载状态
2. 在匹配文件的 AST 中查找目标行号的声明
3. 支持三种声明形式：
   - `short_var_declaration` (`x := f()`)
   - `var_spec` (`var x Foo`)
   - `typed_declaration` (`type T struct{}`)
4. 从 `types.Info` 中获取声明的类型

**用途**: 供合约提取管道（contract pipeline）使用，避免重复 5-10s 的包加载开销。

---

## 多仓库隔离

**实现位置**: `provider_enrich.go:31-68`

**机制**:
- 实现 `semtypes.RepoScopedProvider` 接口
- 使用 `pkgName` 限定图扫描范围
- 每个仓库独立缓存加载状态（`stashes` map）
- 图修改操作通过 `ResolveMutex` 串行化

---

## 语义补充产出

| 产出类型 | 说明 | 置信度 |
|----------|------|--------|
| 节点 `semantic_type` | 完整类型签名 | N/A（元数据） |
| 节点 `return_type` | 函数返回类型 | N/A（元数据） |
| `EdgeCalls` 确认/新增 | 函数调用关系 | 1.0 (EXTRACTED) |
| `EdgeReferences` 确认/新增 | 类型/变量引用 | 1.0 (EXTRACTED) |
| `EdgeImplements` 确认/新增 | 接口实现关系 | 1.0 (EXTRACTED) |
| `EdgeDependsOnModule` 新增 | 外部符号模块归属 | 1.0 (EXTRACTED) |
| 外部符号节点 | 标准库/模块缓存符号 | N/A（新节点） |
| 模块节点 | Go 模块信息 | N/A（新节点） |

---

## 与 LSP Provider 的差异

| 维度 | GoAnalysis | LSP |
|------|------------|-----|
| 分析深度 | 编译器级完整类型检查 | 基于 LSP 协议的交互查询 |
| 外部符号 | 物化为真实图节点 | 不处理 |
| 接口实现 | 检查 T 和 *T 两种形式 | 仅查询 implementation |
| 调用图 | 可选 SSA VTA 调用图 | 仅调用层次 |
| 增量支持 | 不支持（全量重加载） | 不支持 |
| 语言范围 | 仅 Go | 22+ 种语言 |
