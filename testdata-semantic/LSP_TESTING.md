# LSP 集成测试说明

本文档说明 semantic/testdata-semantic 下真实 LSP 集成测试的调用方式。执行 Go 命令前按根项目专项规范初始化固定缓存及工作区环境。

## 执行方式

在 semantic 目录执行：

```powershell
$env:TEST_LSP = '1'
go test ./testdata-semantic -run '^TestData.*LSP$' -count=1 -timeout=15m -v
```

严格验收使用 TEST_LSP_STRICT=1，无需同时设置 TEST_LSP。严格模式覆盖 -short，并将 provider 缺失、健康检查失败等环境问题作为失败。

## 失败与跳过规则

- 未启用集成测试时跳过；非严格模式的 -short 跳过长集成测试。
- 非严格模式下，provider 不可用或健康检查失败可以跳过。
- provider 就绪后，语义增强报错、结果为空、必需关系边缺失一律失败，不允许以跳过掩盖回归。
- TestLSPAssertionsRejectSemanticFailures 通过独立子进程验证上述三个失败分支。

## Go 工作区环境

Go LSP 启动和健康检查按分析根目录选择环境：存在本地 go.work 时使用该文件；仅有 go.mod 时使用 GOWORK=off，避免继承无关的外层工作区。显式 provider GOWORK 配置优先。其他语言及全局进程环境保持原有行为。

## 常见依赖

| 语言 | 常见 provider |
| --- | --- |
| C / C++ | clangd |
| Go | gopls |
| Rust | rust-analyzer |
| Kotlin | kotlin-language-server |
| C# | omnisharp |
| JavaScript / TypeScript | typescript-language-server 和其可解析的 TypeScript 安装 |
| PHP | phpactor 或 intelephense |
| Java | JDT LS |

依赖应符合项目 provider 配置，并能通过 readiness 检查；具体调用与断言以各语言测试为准。

JS/TS 不要求独立的 tsserver PATH 命令：服务器可使用项目本地或自身安装目录中的 TypeScript。共享 JS fixture 提供 jsconfig.json；TS fixture 使用 tsconfig.json。

管理器在已启用且可发现的 provider 中按优先级选择；缺失的 phpactor 不再遮挡已安装的 intelephense。可发现但健康检查失败的优先 provider 仍会报错，不会被自动隐藏。测试 readiness 与增强执行使用同一选择入口。

当前 Windows PHP 无法满足所下载 Phpactor PHAR 的 posix 扩展要求，因此该主机使用 Intelephense。JS/TS/PHP 的关系断言还检查 LSP 来源和实际 provider 证据，不能仅凭原有 AST 边通过。
