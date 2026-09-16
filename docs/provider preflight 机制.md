# Semantic Provider Preflight

> 状态：已实现。当前实现位于 `semantic/lspprovider/provider_preflight.go`，配置字段
> 位于 `semantic/semtypes/providerconfig.go`。

## 1. 作用

LSP Provider 启动前可执行受控的、具名的工作区预检任务，用于准备语言服务依赖的
构建元数据。预检不是任意命令执行接口，也不替代 Provider 的 HealthCheck。

## 2. 当前配置

`LSPProviderConfig.Preflights` 保存按声明顺序执行的任务名：

```go
Preflights []string `mapstructure:"preflights" yaml:"preflights,omitempty"`
```

当前内置任务只有 `cargo-check`，由 rust-analyzer 默认配置使用。空名称会跳过，未知
名称直接返回 `unsupported` 错误；新增任务必须在代码中显式注册分支并配套测试。

## 3. 执行时序

`Provider.EnsureClient` 在连接或启动 LSP 进程前调用 `runPreflights`：

```text
EnsureClient
  ├─ runPreflights(workspaceRoot)
  │    └─ 按顺序执行具名任务
  ├─ dialOrSpawn
  └─ initializeClient / WaitUntilReady
```

任一任务失败都会阻止本次 Provider 初始化并返回错误。任务执行使用 Provider 的
环境变量；当前实现调用 `cargo check --quiet`，成功后才继续启动 rust-analyzer。

## 4. cargo-check 行为

`runCargoCheckPreflight` 的规则：

1. 工作区没有 `Cargo.toml` 时跳过；
2. 有 `Cargo.toml` 但 PATH 中没有 `cargo` 时失败；
3. 执行 `cargo check --quiet`，工作目录为工作区根目录；
4. cargo 返回非零状态时保留输出片段并失败，不把编译错误伪装成 LSP 可用；
5. 任务成功后记录 debug 日志。

该任务不会直接修改图；它只准备工作区，之后仍由 LSP Provider 完成语义查询和图
增强。预检发生在每次需要建立新客户端的启动路径，已存活的客户端不会重复启动。

## 5. 扩展约束

未来可以增加 Maven/Gradle、npm 或其他语言的内置任务，但必须满足：

- 使用固定任务名和受审查的实现，不接受配置中的任意 argv；
- 尊重 Context、工作区边界和 Provider 环境；
- 明确“缺少项目文件时跳过”与“环境/执行失败时中止”的区别；
- 为成功、跳过、命令缺失和非零退出分别提供测试。
