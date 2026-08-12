# `semantic/scipstrategy` SCIP 语义策略

## 概述

`scipstrategy` 将 SCIP 符号和角色映射为统一的代码图节点类型与边类型。它支持按索引器名称和语言选择专用策略，并提供通用回退实现。

## 核心组件

- `SCIPStrategy`：定义策略名称、匹配条件、边类型推断和符号名提取。
- `Register`、`Resolve`：维护策略注册表并选择最佳策略。
- `DefaultStrategy`：适用于未匹配专用语言的通用规则。
- `GoStrategy`：针对 Go SCIP 索引的符号和关系规则。

## 设计约定

策略只负责解释 SCIP 事实，不负责读取索引文件或写入存储。目标节点类型不明确时应返回保守的候选类型，避免生成错误的语义关系。

## 测试

```bash
go test ./scipstrategy
```
