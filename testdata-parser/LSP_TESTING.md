# LSP 集成测试说明

本文档说明 semantic/testdata-parser 下真实 LSP 集成测试的调用方式。

## 默认行为

LSP 集成测试依赖外部语言服务器，默认不会执行：

`powershell
go test ./testdata-parser -run LSP -count=1 -timeout 15m -v
`

未设置 TEST_LSP 时，所有 LSP 用例会 skip。

## 统一执行方式

在 PowerShell 中执行：

`powershell
 =  1
go test ./testdata-parser -run LSP -count=1 -timeout 15m -v
`

在 cmd 中执行：

`cmd
set TEST_LSP=1
go test ./testdata-parser -run LSP -count=1 -timeout 15m -v
`

## 跳过规则

设置 TEST_LSP=1 后，各语言用例统一按以下规则处理：

1. 对应 LSP provider 不在 PATH：skip。
2. provider health check 失败：skip。
3. LSP 启动成功但没有返回语义增强结果：skip。
4. LSP 返回结果：继续执行语义断言；若目标边未产出，按 provider 输出不完整处理为 skip。

当前不区分 strict / non-strict 模式；环境不可用不视为代码失败。

## 常见依赖

| 语言 | 常见 provider | 说明 |
| --- | --- | --- |
| C / C++ | clangd | 需要在 PATH 中可执行 |
| Go | gopls | Go LSP 测试统一检查 go provider readiness |
| Rust | ust-analyzer | 需要在 PATH 中可执行 |
| Kotlin | kotlin-language-server | 需要在 PATH 中可执行 |
| C# | omnisharp | health check 超时会 skip |
| JavaScript / TypeScript | 	ypescript-language-server + 	sserver | 	sserver 缺失会 skip |
| PHP | phpactor 或配置中的 PHP provider | 缺失会 skip |
| Java | JDT LS 相关 provider | provider 可用但无结果时会 skip |

## 推荐测试流程

常规回归：

`powershell
go test ./... -count=1
`

真实 LSP 回归：

`powershell
 = 1
go test ./testdata-parser -run LSP -count=1 -timeout 15m -v
`

如果需要完整项目回归，可先跑常规回归，再单独跑真实 LSP 回归。

## 报告文件

部分 LSP 测试会把 diff 或 summary 写入：

`	ext
semantic/testdata-parser/reports/<language>/lsp/
`

这些文件用于人工分析 LSP 增强前后的边变化。提交前应确认报告文件是否属于本次变更需要。

