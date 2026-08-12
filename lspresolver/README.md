# `semantic/lspresolver` LSP 解析辅助

## 概述

`lspresolver` 将 LSP 提供方封装为仓库和文件路径感知的符号解析辅助，向上层提供定义查询，并支持多个仓库前缀的解析器注册管理。

## 主要能力

- `ResolverHelper`：绑定 LSP 提供方、工作区和仓库上下文。
- `Definition`：根据相对路径、行号和符号名称查询定义节点。
- `SupportsPath`：判断某个文件是否由当前辅助对象负责。
- `ResolverHelperRegistry`：按仓库前缀注册、查找和关闭解析辅助。
- 支持延迟创建和池化创建，适合按需启动语言服务器。

## 使用约定

调用方应使用一基行号，并传入相对于工作区的文件路径。解析辅助拥有底层提供方资源，生命周期结束时通过 `Close` 或注册表统一关闭。

## 测试

```bash
go test ./lspresolver
```
