# `semantic/symbolmap` 符号 ID 双向映射

## 概述

`symbolmap` 提供外部语义工具符号 ID 与项目内部 Gortex 节点 ID 之间的双向映射，适用于 SCIP、LSP 等提供方的结果归一化。

## 主要 API

- `NewSymbolMap`：创建空映射。
- `Add`：登记外部符号 ID 与内部节点 ID 的对应关系。
- `GortexID`：通过外部符号 ID 查询内部节点 ID。
- `ExternalID`：通过内部节点 ID反向查询外部符号 ID。
- `Size`：返回当前映射数量。

## 使用约定

映射键应使用提供方返回的稳定符号 ID，内部值应使用 `basetypes.Node` 的规范化 ID。查询不到映射时应由调用方决定跳过关系或进入候选解析流程。

## 测试

```bash
go test ./symbolmap
```
