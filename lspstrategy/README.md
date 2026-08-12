# `semantic/lspstrategy` LSP 语义策略

## 概述

`lspstrategy` 定义 LSP 语义结果到代码图关系的策略接口。它根据提供方、语言、引用上下文和类型关系，将 LSP 返回的符号事实分类为统一的 `basetypes.EdgeKind`。

## 核心组件

- `SemanticStrategy`：语义关系分类策略接口。
- `ReferenceContext`：描述引用位置、来源节点和目标信息。
- `TypeRelationContext`：描述类型关系及其上下文。
- `ClaimContext`：为候选节点确认构造 `enrich.ClaimSpec`。
- `Register`、`Resolve`：注册并按提供方和语言选择策略。
- `DefaultStrategy`：通用回退策略。

## 设计约定

策略只负责解释和分类 LSP 事实，不直接管理 LSP 连接或存储图数据。无法可靠判定时应返回保守结果，由上层决定是否跳过或降级处理。

## 测试

```bash
go test ./lspstrategy
```
