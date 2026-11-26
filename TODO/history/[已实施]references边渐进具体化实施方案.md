# [已实施] `references` 边渐进具体化实施方案

## 1. 目标

降低 `EdgeReferences` 的语义宽泛程度，同时保留解析不完整、跨语言或无法确认时的关系信息。

最终原则：

```text
明确语义 -> 使用已有具体 EdgeKind
无法确认 -> 保留 references，并补充 RefContext / Via / Origin
Semantic 发现更强证据 -> 提升或合并为具体边
```

本方案不立即移除 `EdgeReferences`，也不一次性新增大量边类型。

## 2. 当前问题

`EdgeReferences` 当前同时表示：

- 类型使用；
- 普通符号、变量和常量引用；
- 函数值或回调候选；
- 模板组件使用；
- 框架组件关系；
- MyBatis `include` 和 `resultMap` 关系；
- Semantic provider 无法进一步判断的引用。

因此，`const_edge_kind.go` 中“仅用于类型引用”的注释已经与实际代码不一致。第一步应修正文档语义，再逐步减少不必要的 `references`。

## 3. 迁移规则

### 3.1 优先使用已有边类型

| 可确定的语义 | 使用的边 |
|---|---|
| 直接调用 | `calls` |
| 创建实例 | `instantiates` |
| 变量、字段读取 | `reads` |
| 变量、字段写入 | `writes` |
| 参数、变量、字段与声明类型绑定 | `typed_as` |
| 类型继承 | `extends` |
| 接口实现 | `implements` |
| 类型组合 | `composes` |
| 类型别名 | `aliases` |
| 模块或包依赖 | `imports` / `re_exports` |

判断依据必须是使用位置和语法角色，不能只根据目标节点类型决定边类型。

### 3.2 暂时保留的引用

以下场景暂不新增 EdgeKind：

- 函数作为值传递：`references + RefContextCallback`；
- 泛型参数：`references + RefContextGenericArg`；
- 类型断言、类型约束和一般类型使用：`references + RefContextType`；
- PHPDoc 返回类型：`references + RefContextReturnType`；
- 模板组件使用：`references + RefContextTemplate`；
- 无法区分读取、写入或调用的普通符号引用。

禁止产生无法解释的裸 `references`。除非已有更精确的 `Via`，剩余引用应至少带有 `MetaRefContext`，并保留正确的 `Origin`。

### 3.3 MyBatis 关系

第一阶段继续使用：

- `include`：`references + ViaMybatisInclude`；
- `resultMap`：`references + ViaMybatisResultMap`。

暂不新增 `includes` 或 `uses_mapping`。只有当 SQL fragment 展开链、映射复用查询或影响分析形成稳定查询需求时，才新增专用边，并同步增加语义契约、持久化和测试。

## 4. Parser 改造顺序

按以下顺序收紧生成逻辑：

1. Go 类型使用：检查 `query_walk_dispatch.go` 中 `ftype`、`ctype`、`vtype`、`ptype`、`assert`、`assertq`，可表达声明类型绑定的改为 `typed_as`，纯类型名称使用继续保留 `references + RefContextType`。
2. Go 函数使用：调用表达式生成 `calls`；函数作为值传递继续生成 callback 引用。
3. Go 变量和字段：结合赋值左值、增减操作和普通表达式分别生成 `writes`、`reads`。
4. PHPDoc：只有能确认函数返回关系时才使用已有 `returns`；否则保留 `references + RefContextReturnType`。
5. 模板和框架：先确认是否为实例化、调用或框架入口；无法确认时保留现有 `references` 和上下文信息。
6. MyBatis：保持现有 `Via` 区分，不在本阶段扩张 Kind。

重点检查文件：

- `parser/languages/golang/query_walk_dispatch.go`
- `parser/languages/langutils/fn_value.go`
- `parser/languages/langutils/template_usage.go`
- `parser/languages/langutils/framework.go`
- `parser/languages/php/phpdoc.go`
- `parser/direct/mybatis/extractor.go`

## 5. Semantic 改造规则

### 5.1 Go analysis

调整 `inferEdgeKindFromObj` 和外部符号 fallback：

- `TypeName` 不再无条件等同于 `references`，结合 AST 使用位置判断 `typed_as`、`calls` 或类型引用；
- `Var`、`Const` 根据读写上下文判断 `reads` 或 `writes`；
- 函数符号仅在直接调用位置提升为 `calls`；
- 函数值、回调和无法判断的符号继续保留 `references`。

涉及：

- `semantic/goanalysis/provider_enrich_helpers.go`
- `semantic/goanalysis/externals_stub.go`
- `semantic/goanalysis/provider_enrich.go`

### 5.2 LSP / SCIP

默认策略不应把所有引用直接定义为具体业务关系。应按以下顺序处理：

1. 复用 Parser 已有的上下文和边；
2. 根据 LSP / SCIP 的调用、类型、读写证据提升边；
3. 无法判断时保留 `references`；
4. 只合并证据，不因 provider 信息不足删除 Parser 已有边。

涉及：

- `semantic/lspprovider/enrich_edges.go`
- `semantic/lspstrategy/default.go`
- `semantic/scipstrategy/default.go`
- `semantic/scipstrategy/go_strategy.go`
- `semantic/scip/enrich_utils.go`

### 5.3 边生命周期

边提升必须遵循：

```text
references -> calls / instantiates / reads / writes / typed_as
```

提升时合并 `Origin`、`Via`、位置和元数据；同一语义关系不重复持久化。若新证据不足以证明旧边错误，则保留旧边，不执行删除。

## 6. 基础设施调整

需要同步检查但不立即改变查询模型：

- `const_edge_kind.go`：修正 `EdgeReferences` 注释，明确其为 fallback relation；
- `const_edge_ref_context.go`：保证所有 fallback 引用可以推导或读取上下文；
- `edge_semantic_contract.go`：确认具体边迁移后的端点满足已有契约；
- `relation_family.go`：继续将 `references` 归入 structural，仅作为查询分类，不代替具体 Kind；
- 去重逻辑：确保 `references` 与提升后的具体边不会形成同语义重复边。

## 7. 测试和验收

### 7.1 必须增加的测试

- Go 类型声明、类型断言、泛型参数；
- 函数直接调用与函数值传递；
- 变量读取、赋值、增量和复合赋值；
- Semantic provider 对已有 Parser 边的确认和提升；
- LSP / SCIP provider 不完整时保留 Parser 边；
- MyBatis `include`、`resultMap` 的 `Via` 不丢失；
- 同一关系被多个 provider 发现时正确去重和合并证据。

### 7.2 验收标准

1. 能明确判断的调用、实例化、读写和类型绑定不再生成 `references`。
2. 剩余 `references` 均可通过 `RefContext`、`Via` 或 `Origin` 解释。
3. Semantic provider 不因信息缺失删除 Parser 产生的有效边。
4. 现有边端点契约、去重、持久化和查询测试全部通过。
5. MyBatis 场景在没有稳定查询需求前不新增专用 Kind。
6. 统计迁移前后各场景 `EdgeReferences` 数量，确认下降且没有关系丢失。

## 8. 分阶段交付

### 阶段一：收紧已有类型

只使用现有 `calls`、`instantiates`、`reads`、`writes`、`typed_as` 等边，修正文档和测试。

### 阶段二：统一 Semantic 提升

统一 Go analysis、LSP、SCIP 的分类优先级、证据合并和 fallback 行为。

### 阶段三：评估新 Kind

基于真实查询需求评估 `includes`、`uses_mapping` 等候选类型；若需求不足，则继续使用 `references + Via`。

### 阶段四：质量收口

补充统计、回归测试和边语义契约，确认所有剩余 `references` 都具有明确解释。
