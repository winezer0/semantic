# Gortex Semantic Preflight 机制设计方案

## 1. 背景与问题

在 Gortex 的语义分析模块中，我们支持通过 LSP (Language Server Protocol) 来提取代码的语义边（如定义、引用、调用关系等）。然而，在实际应用中，我们遇到了一个核心问题：**LSP 服务端通常是被动分析工具，强依赖于外部的构建状态。**

以 `rust-analyzer` 为例：
- 它不会主动去下载依赖或执行完整的编译。
- 如果工作区中没有预先生成的构建元数据（如 `target` 目录、`Cargo.lock`），它只能进行非常有限的语法分析，导致提取的语义边数量为 0。
- 即使配置了 `cargo.buildScripts.enable: true`，在没有初始构建缓存的情况下，它也无法建立完整的语义图。

最初考虑的解决方案是在配置文件中允许用户定义简单的命令行数组（如 `[["cargo", "check"]]`）在 LSP 启动前执行。但这种方案存在明显的局限性：
- **脆弱性**：无法优雅处理跨平台差异、命令缺失、网络波动等问题。
- **缺乏上下文**：无法智能判断是否真的需要执行（例如，如果缓存已存在且是最新的）。
- **错误处理粗糙**：无法区分“代码语法错误”（LSP 仍可部分工作，应容忍）和“环境错误”（如找不到 cargo，应中止）。
- **安全风险**：允许执行任意命令存在安全隐患。

## 2. 目标

设计一个结构化、可扩展、安全且健壮的**预检/预处理 (Preflight)** 机制，用于在 LSP Provider 启动前准备必要的工作区环境。

核心目标：
1.  **解耦**：将构建准备工作与 LSP 核心逻辑分离。
2.  **健壮性**：提供精细的错误处理和智能的执行判断（按需执行）。
3.  **安全性**：通过内置的、经过审查的实现来执行任务，避免任意命令注入。
4.  **可扩展性**：方便未来为其他语言（如 Java 的 Maven/Gradle，Node.js 的 npm/yarn）添加预处理支持。

## 3. 架构设计

### 3.1 核心概念

- **`Preflight` 接口**：定义了一个预处理任务的标准行为（检查是否需要执行、执行具体逻辑）。
- **`PreflightRegistry`**：一个全局注册表，用于管理所有可用的 `Preflight` 实现。
- **配置驱动**：在 `LSPProviderConfig` 中通过名称引用需要的 `Preflight` 任务，而不是直接写命令行。

### 3.2 接口定义 (`internal/semantic/semtypes/preflight.go`)

```go
package semtypes

import (
	"context"
	"go.uber.org/zap"
)

// Preflight 定义了在 LSP Provider 启动前需要执行的预处理任务。
type Preflight interface {
	// Name 返回预处理任务的唯一名称标识（如 "cargo-check", "npm-install"）。
	Name() string

	// Check 判断当前工作区是否满足执行此任务的条件，以及是否真的需要执行。
	// 返回值:
	// - needed: 是否需要执行 Execute。例如，如果发现 target 目录已存在且是最新的，可以返回 false。
	// - err: 如果环境严重缺失（如找不到必要的构建工具），返回 error 以中止后续流程。
	Check(workspaceRoot string, logger *zap.Logger) (needed bool, err error)

	// Execute 执行具体的预处理逻辑。
	// ctx 用于控制超时和取消。
	// 注意：Execute 内部应妥善处理非致命错误（如代码编译报错），通常这类错误不应返回 error 阻断 LSP 启动。
	Execute(ctx context.Context, workspaceRoot string, logger *zap.Logger) error
}
```

### 3.3 配置扩展 (`internal/semantic/semtypes/providerconfig.go`)

```go
type LSPProviderConfig struct {
	// ... 现有字段 ...

	// Preflights 声明该 Provider 启动前需要的预检任务名称列表。
	// 按照列表顺序依次执行。
	Preflights []string `mapstructure:"preflights" yaml:"preflights,omitempty"`
}
```

### 3.4 执行流程 (`internal/semantic/lspprovider/provider_client.go`)

在 `Provider` 准备启动底层 LSP 进程之前，插入 Preflight 执行阶段：

1. 遍历 `p.spec.Preflights` 列表。
2. 从注册表中获取对应的 `Preflight` 实例。
3. 调用 `Check(workspaceRoot)`。
   - 如果返回 `error`，记录日志并**中止** Provider 初始化。
   - 如果返回 `needed == false`，跳过当前任务，继续下一个。
4. 调用 `Execute(ctx, workspaceRoot)`。
   - 如果返回 `error`，记录日志并**中止** Provider 初始化。
5. 所有 Preflight 任务成功完成后，继续原有的 LSP 进程启动和连接逻辑。

## 4. 内置实现示例：`cargo-check`

为了解决 Rust 的问题，我们将内置一个 `cargo-check` 的 Preflight 实现。

```go
// internal/semantic/lspprovider/preflight_cargo.go

type CargoCheckPreflight struct {}

func (c *CargoCheckPreflight) Name() string { return "cargo-check" }

func (c *CargoCheckPreflight) Check(workspaceRoot string, logger *zap.Logger) (bool, error) {
	// 1. 检查是否为 Rust 项目
	if _, err := os.Stat(filepath.Join(workspaceRoot, "Cargo.toml")); os.IsNotExist(err) {
		logger.Debug("Cargo.toml not found, skipping cargo-check")
		return false, nil
	}

	// 2. 检查环境依赖
	if _, err := exec.LookPath("cargo"); err != nil {
		return false, fmt.Errorf("cargo command not found in PATH")
	}

	// 3. 智能跳过逻辑 (可选，初期可简单返回 true)
	// 例如：检查 target 目录的修改时间是否晚于所有 .rs 文件的修改时间

	return true, nil
}

func (c *CargoCheckPreflight) Execute(ctx context.Context, workspaceRoot string, logger *zap.Logger) error {
	logger.Info("running cargo check to prepare workspace metadata")

	// 使用 --message-format=json 可以避免输出大量人类可读的颜色字符，方便后续可能的解析
	cmd := exec.CommandContext(ctx, "cargo", "check", "--workspace", "--message-format=json")
	cmd.Dir = workspaceRoot

	output, err := cmd.CombinedOutput()
	if err != nil {
		// 关键点：cargo check 失败（如代码有语法错误、类型错误）是非常常见的。
		// 这种情况下，rust-analyzer 依然可以提供部分语义信息。
		// 因此，我们记录警告，但**不返回 error**，允许 LSP 继续启动。
		logger.Warn("cargo check finished with non-zero exit code (LSP will still start)",
			zap.Error(err),
			// 截断输出以防日志过大
			zap.ByteString("output_snippet", truncate(output, 512)))
		return nil
	}

	logger.Info("cargo check completed successfully")
	return nil
}
```

## 5. 未来扩展

这种设计的优势在于极强的可扩展性。未来我们可以轻松添加：

- **`npm-install`**: 检查 `package.json`，如果 `node_modules` 不存在则执行 `npm install`，为 TypeScript LSP 准备环境。
- **`mvn-compile`**: 检查 `pom.xml`，执行 `mvn compile` 下载依赖，为 Java LSP (jdtls) 准备环境。
- **`go-mod-tidy`**: 检查 `go.mod`，执行 `go mod tidy` 和 `go mod download`。

通过将这些复杂的、特定于语言的准备逻辑封装在独立的 `Preflight` 实现中，Gortex 的核心 LSP 调度逻辑将保持简洁和稳定。
