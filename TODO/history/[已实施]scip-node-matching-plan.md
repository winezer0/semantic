# [已实施] SCIP 节点匹配辅助方案

## 背景

`semantic/scip` 在认领 parser 预生成边时，需要从多个候选边中选择最可能对应 SCIP 关系的候选。现有实现使用 `param`、`module`、`symbol`、`external`、`unknown` 五类粗粒度字符串作为评分加分项，存在节点类型信息丢失、模块来源与节点类型混用，以及新增 `NodeKind` 后容易落入 `unknown` 等问题。

## 目标

在 `semantic/pathmatch` 建立独立的、无存储依赖的匹配辅助包，供 `scip` 包提取节点匹配特征并进行候选排序。真实节点类型以 `NodeKind` 为准，模块来源以 `ModuleClass` 为准；粗粒度分类仅作为元数据不完整时的兜底。

## 设计

### 匹配信息

匹配辅助包定义统一的节点信息结构，包含：

- 节点 ID、`NodeKind`、`ModuleClass` 和解析状态；
- 符号名、owner、模块名和源代码行号。

辅助包只处理纯数据，不依赖 `memstore`，由调用方负责从图中补齐节点信息。

### 匹配优先级

按证据强度排序：

1. 目标 ID 完全一致；
2. 两边 `NodeKind` 都已知且一致；
3. 两边 `ModuleClass` 都已知且一致；
4. 名称、owner、模块和行号一致；
5. 仅在 `NodeKind` 缺失时使用粗粒度 `NodeFamily`；
6. 明确类型冲突的候选不应被粗分类加分。

`KindParam` 与 `KindLocal`、`KindFunction` 与 `KindMethod` 等保持区分。`external` 不作为节点类别，而作为模块来源属性。

### 候选决策

候选比较使用有序匹配证据，而不是依赖难以校准的魔法分值。若最高候选不唯一，则保持不认领，交由调用方新增 SCIP 边，避免错误修改已有边。

## 接入范围

- 新增 `semantic/pathmatch` 公共纯匹配包；
- `semantic/scip` 保留边认领流程，但改用 `pathmatch` 提供的节点特征和比较结果；
- 不修改 `parser/basetypes`；
- 不改变节点 ID、边结构或持久化格式。

## 测试计划

覆盖以下场景：

- 精确 `NodeKind` 匹配与冲突；
- `ModuleClass` 匹配与本地/外部区分；
- unresolved 节点和旧格式 ID；
- 缺失 `NodeKind` 或 `ModuleClass` 时的 fallback；
- 多候选同分时不认领；
- 精确目标 ID 优先于其他证据。

## 实施结果

1. 已创建 `semantic/pathmatch` 包及纯数据 API；
2. 已从 `semantic/scip` 提取节点信息并接入候选评分；
3. 已补充单元测试并修复 worktree 测试映射问题；
4. 已完成 `go test ./...` 验证。
