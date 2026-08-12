# `semantic/health` 语义提供方健康检查

## 概述

`health` 检查外部语义提供方是否可用，例如 Go 分析器、LSP 服务或其他命令行工具。它将命令可执行性、项目配置和 LSP 通信检查统一为可复用的健康检查能力。

## 主要能力

- `Check`、`CheckTimeout`：根据健康检查规格验证命令和项目环境。
- `cmdcheck`：执行命令、匹配期望输出并控制超时和退出行为。
- `lspcheck`：启动或连接 LSP 服务，检查初始化、项目配置和基础通信。
- 使用 `semtypes.HealthCheckSpec`、`LSPHealthCheckSpec` 描述检查规则。

## 使用约定

健康检查属于启动前或提供方切换前的探测操作，不应将一次临时失败直接等同于代码解析失败。调用方应设置合理超时，并根据返回错误决定降级或禁用相应提供方。

## 测试

```bash
go test ./health/...
```
