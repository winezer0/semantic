# `semantic/enrich` 语义结果增强

## 概述

`enrich` 为解析器生成的节点和边提供统一的语义增强操作。它负责确认、否定和补充关联边，写入提供方信息，并在内存存储中执行安全查询。

## 主要能力

- `ConfirmEdge`、`ConfirmEdgeInStore`：确认已有关系及其来源。
- `RefuteEdge`：移除或标记不成立的关系。
- `AddSemanticEdge`：添加带来源和语义属性的边。
- `EnrichNodeMeta`：为节点补充提供方元数据。
- 按文件、行号、名称、限定名和语言匹配节点或边。
- `ClaimSpec` 与候选匹配辅助：为推测关系选择最佳目标。

## 使用约定

需要访问图数据时使用 `memstore.Store` 接口，不依赖具体存储实现。边的来源和置信度应使用 `basetypes` 中的统一字段和常量，避免在增强层重新定义语义。

## 测试

```bash
go test ./enrich
```
