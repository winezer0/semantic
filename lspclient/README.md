# `semantic/lspclient` LSP 客户端

## 概述

`lspclient` 提供面向语义分析的 JSON-RPC/LSP 客户端，负责启动或连接语言服务器、发送请求、接收通知以及管理协议对象。

## 核心组件

- `Client`：管理请求 ID、响应等待、通知处理和服务关闭。
- `Transport`：抽象进程管道或网络连接；内置 `SpawnTransport` 和 `DialTransport`。
- `Call`、`Notify`：分别发送带响应请求和单向通知。
- `OnNotification`、`OnRequest`：注册服务器通知和反向请求处理器。
- LSP 协议结构体：初始化、定义、引用、调用层次、类型层次、代码操作、诊断和工作区编辑等。

## 生命周期

客户端创建后应完成服务初始化，使用结束时调用 `Shutdown` 或 `Close`。传输层断开、服务器退出和 JSON-RPC 错误都应由调用方检查并进入适当的降级流程。

## 测试

```bash
go test ./lspclient
```
