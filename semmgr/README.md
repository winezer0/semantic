# `semantic/semmgr` 语义提供方管理器

## 概述

`semmgr` 统一管理 Go 分析、LSP、SCIP 和其他语义提供方，负责提供方注册、语言选择、配置、健康状态和资源关闭，并协调语义增强流程。

## 主要能力

- `Manager`：维护提供方集合、配置和运行状态。
- `RegisterProvider`：注册自定义提供方；`RegisterBuiltinProviders`：注册内置提供方。
- `ProviderForLanguage`：按语言选择可用提供方。
- `BuildLSPHelper`：创建带工作区和仓库上下文的 LSP 解析辅助。
- `EnrichAll`、`EnrichFile`：对全量图数据或单个文件执行语义增强。
- `Stats`、`Enabled`、`HasProviders`：查询运行状态；`Close`：释放资源。

## 生命周期

通常在应用启动时创建 `Manager`、加载配置并注册提供方，在索引结束或服务退出时调用 `Close`。提供方不可用时，管理器应允许上层继续使用其他解析能力。

## 测试

```bash
go test ./semmgr
```
