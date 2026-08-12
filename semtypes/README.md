# `semantic/semtypes` 语义层公共类型

## 概述

`semtypes` 定义语义提供方、健康检查、LSP 辅助、配置和增强结果等公共接口与数据结构。它是 `semantic` 各实现包之间的低耦合协议层。

## 主要内容

- `Provider`、`SupplementalProvider`、`RepoScopedProvider`：提供方能力接口。
- `LSPHelper`：定义、引用等 LSP 解析能力接口。
- `Config` 及各类 provider 配置：统一描述语义服务启用状态和运行参数。
- `HealthCheckSpec`、`LSPHealthCheckSpec`：命令和 LSP 健康检查规则。
- `ProviderStatus`、`EnrichResult`：提供方状态和增强结果。

## 设计约定

该包只定义跨模块共享的类型和接口，不负责启动进程、连接 LSP、读取 SCIP 或修改图存储。具体行为由 `goanalysis`、`lspprovider`、`scip` 和管理器等实现包提供。

## 测试

```bash
go test ./semtypes
```
