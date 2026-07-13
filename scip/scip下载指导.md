# SCIP 索引器下载与安装指导

## 概述

本文档列出所有常见 SCIP 索引器（SCIP indexer）的安装方式和下载来源。
SCIP 索引器负责对源代码执行编译器级分析，输出 `index.scip` protobuf 文件供代码导航使用。

---

## 各语言索引器安装指南

### Go

| 项目 | 信息 |
|------|------|
| 仓库 | [scip-code/scip-go](https://github.com/scip-code/scip-go) |
| 安装 | `go install github.com/scip-code/scip-go/cmd/scip-go@latest` |
| 验证 | `scip-go --version` |
| 索引 | `scip-go`（在 Go module 根目录执行） |

> 注意：旧版仓库为 `sourcegraph/scip-go`，现已迁移至 `scip-code/scip-go`。

---

### TypeScript / JavaScript

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-typescript](https://github.com/sourcegraph/scip-typescript) |
| 安装 | `npm install -g @sourcegraph/scip-typescript` |
| 验证 | `scip-typescript --version` |
| 索引 | `scip-typescript index --infer-tsconfig`（JS 项目）或 `scip-typescript index`（TS 项目） |

---

### Python

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-python](https://github.com/sourcegraph/scip-python) |
| 安装 | `npm install -g scip-python-plus`（社区增强版） |
| 验证 | `scip-python --version` |
| 索引 | `scip-python` |

> 注意：npm 包名 `scip-python-plus`，但其可执行文件仍为 `scip-python`。

---

### Java / Scala / Kotlin

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-java](https://github.com/sourcegraph/scip-java) |
| 安装 | Docker: `docker run sourcegraph/scip-java:latest scip-java index` |
| 备选 | Coursier: `coursier launch com.sourcegraph:scip-java_2.13:latest -- index` |
| 验证 | `scip-java --version` |
| 索引 | `scip-java index`（在 Maven/Gradle/sbt 项目根目录） |

支持构建工具：Maven、Gradle、sbt、Bazel。
需要 JVM（Java 8 / 11 / 17 / 21）。

---

### C# / Visual Basic (.NET)

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-dotnet](https://github.com/sourcegraph/scip-dotnet) |
| 安装 | 从 [Releases](https://github.com/sourcegraph/scip-dotnet/releases) 下载 |
| Docker | `docker run sourcegraph/scip-dotnet:latest scip-dotnet index` |
| 验证 | `scip-dotnet --version` |
| 索引 | `scip-dotnet index`（在 .NET 项目根目录） |

---

### Ruby

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-ruby](https://github.com/sourcegraph/scip-ruby) |
| 安装 | 从 [Releases](https://github.com/sourcegraph/scip-ruby/releases) 下载 |
| 备选 | `gem install scip-ruby` |
| 验证 | `scip-ruby --version` |
| 索引 | `bundle exec scip-ruby .`（或 `scip-ruby .`） |

基于 Sorbet 类型检查器。

---

### C / C++

| 项目 | 信息 |
|------|------|
| 仓库 | [sourcegraph/scip-clang](https://github.com/sourcegraph/scip-clang) |
| 安装 | 从 [Releases](https://github.com/sourcegraph/scip-clang/releases) 下载 |
| 验证 | `scip-clang --version` |
| 索引 | `scip-clang --compdb-path=compile_commands.json` |

需要生成 `compile_commands.json`（通过 CMake、Bear、compiledb 等工具）。

---

### Rust

| 项目 | 信息 |
|------|------|
| 仓库 | [rust-lang/rust-analyzer](https://github.com/rust-lang/rust-analyzer) |
| 安装 | `rustup component add rust-analyzer` |
| 验证 | `rust-analyzer --version` |
| 索引 | `rust-analyzer scip` |

rust-analyzer 内建 SCIP 输出能力，不依赖额外索引器包。

---

### Dart

| 项目 | 信息 |
|------|------|
| 仓库 | [Workiva/scip-dart](https://github.com/Workiva/scip-dart) |
| 安装 | `dart pub global activate scip_dart` |
| 验证 | `scip-dart --version` |
| 索引 | `dart pub global run scip_dart ./`（在 Dart 项目根目录） |

---

### PHP

| 项目 | 信息 |
|------|------|
| 仓库 | [davidrjenni/scip-php](https://github.com/davidrjenni/scip-php) |
| 安装 | 从 [Releases](https://github.com/davidrjenni/scip-php/releases) 下载 |
| 验证 | `scip-php --version` |
| 索引 | `scip-php`（在 PHP 项目根目录） |

---

## 全部索引器一览

| 索引器 | 语言 | 仓库链接 | 安装方式 |
|--------|------|----------|---------|
| scip-go | Go | [scip-code/scip-go](https://github.com/scip-code/scip-go) | `go install` |
| scip-typescript | TypeScript / JavaScript / Vue | [sourcegraph/scip-typescript](https://github.com/sourcegraph/scip-typescript) | `npm install -g @sourcegraph/scip-typescript` |
| scip-python | Python | [sourcegraph/scip-python](https://github.com/sourcegraph/scip-python) | `npm install -g scip-python-plus` |
| scip-java | Java / Scala / Kotlin | [sourcegraph/scip-java](https://github.com/sourcegraph/scip-java) | Docker / Coursier |
| scip-dotnet | C# / Visual Basic | [sourcegraph/scip-dotnet](https://github.com/sourcegraph/scip-dotnet) | Releases 下载 / Docker |
| scip-ruby | Ruby | [sourcegraph/scip-ruby](https://github.com/sourcegraph/scip-ruby) | Releases 下载 / gem |
| scip-clang | C / C++ | [sourcegraph/scip-clang](https://github.com/sourcegraph/scip-clang) | Releases 下载 |
| rust-analyzer | Rust | [rust-lang/rust-analyzer](https://github.com/rust-lang/rust-analyzer) | `rustup component add rust-analyzer` |
| scip-dart | Dart | [Workiva/scip-dart](https://github.com/Workiva/scip-dart) | `dart pub global activate scip_dart` |
| scip-php | PHP | [davidrjenni/scip-php](https://github.com/davidrjenni/scip-php) | Releases 下载 |

---

## 辅助工具

### SCIP CLI（索引文件分析工具）

| 项目 | 信息 |
|------|------|
| 仓库 | [scip-code/scip](https://github.com/scip-code/scip) |
| 安装 | `go install github.com/scip-code/scip/cmd/scip@latest` |
| 或 | 从 [Releases](https://github.com/scip-code/scip/releases) 下载二进制 |
| 子命令 | `lint` `print` `snapshot` `stats` `test` `expt-convert` |
| 用法示例 | `scip stats --from index.scip` / `scip print index.scip` |

### scip-query（基于 SQLite 的 SCIP 查询工具）

| 项目 | 信息 |
|------|------|
| 仓库 | [scip-query (npm)](https://www.npmjs.com/package/scip-query) |
| 安装 | `npm install -g scip-query` |
| 功能 | 跨语言代码智能 CLI，支持引用查询、死代码分析、耦合度分析等 |
| 用法 | `scip-query stats` / `scip-query refs <symbol>` |

---

## 环境变量与 PATH 配置建议

各索引器二进制通过 `exec.LookPath()` 查找，需确保其位于 `PATH` 环境变量中：

```bash
# Go 安装的二进制默认在 $GOPATH/bin
export PATH=$PATH:$(go env GOPATH)/bin

# npm 全局安装的二进制
export PATH=$PATH:$(npm root -g)/bin

# Dart 全局激活的二进制
export PATH=$PATH:$HOME/.pub-cache/bin
```

Windows 用户需将对应路径添加到系统 `PATH` 环境变量中。
