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
| JavaScript / TypeScript | typescript-language-server 和 tsserver |
| PHP | phpactor |
| Java | JDT LS |

依赖应符合项目 provider 配置，并能通过 readiness 检查；具体调用与断言以各语言测试为准。