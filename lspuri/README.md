# `semantic/lspuri` LSP 路径与 URI 工具

## 概述

`lspuri` 负责文件系统路径、`file://` URI 和仓库相对路径之间的转换，统一处理不同平台的路径分隔符、盘符和 URI 转义。

## 主要 API

- `PathToURI`：将本地路径转换为 `file://` URI。
- `URIToAbsPath`：将文件 URI 转换为绝对文件路径。
- `URIToRepoRel`：将文件 URI 转换为相对于仓库根目录的路径。

## 使用约定

跨 LSP 协议传递文件位置时使用 URI；访问本地文件或图索引时使用路径。仓库根目录应使用绝对路径，以避免相对路径解析受到当前工作目录影响。

## 测试

```bash
go test ./lspuri
```
