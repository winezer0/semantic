# `semantic/scipclient` SCIP 索引读取器

## 概述

`scipclient` 读取 SCIP 索引文件或 protobuf 数据，将文档、符号、出现位置和关系转换为 Go 结构体，供语义增强和图构建流程消费。

## 核心类型

- `SCIPIndex`：索引的顶层表示。
- `SCIPDocument`：单个源文件及其出现记录。
- `SCIPOccurrence`：符号在文件中的位置、角色和语义标志。
- `SCIPSymbolInfo`、`SCIPRelationship`：符号信息与符号关系。

## 主要能力

- `ParseSCIPFile`：从文件读取 SCIP 索引。
- `DecodeSCIPProtobuf`：解析 protobuf 字节流。
- `ParseSCIPIndexFromReader`：从内存数据读取索引。
- 通过 `IsDefinition`、`IsReference`、`IsCall` 等方法判断出现记录角色。

## 使用注意

输入数据必须符合 SCIP protobuf 格式。读取结果只描述 SCIP 事实，节点 ID 和边类型的映射应由上层策略完成。

## 测试

```bash
go test ./scipclient
```
