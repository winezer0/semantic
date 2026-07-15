# LSP 在线语义增强提供者

## 概述

`lspprovider` 包实现基于 LSP（Language Server Protocol）的语义增强 Provider。

它通过启动或连接外部 LSP 语言服务，执行多阶段语义查询流水线，为图存储中的节点补充语义元数据、确认/新增关联边。

### 定位

- **Layer 4（最高精度）语义服务**：利用真实语言服务提供编译器级别的分析能力
- **在线查询模式**：与 SCIP 离线索引不同，LSP 按需实时查询，支持更精准的符号解析
- **多阶段流水线**：hover → implementation → call hierarchy → type hierarchy → definition fallback → references

---

## 架构总览

```
┌─────────────────────────────────────────────────────────────────────┐
│                        调用方 (semmgr.Manager)                       │
│                              │                                       │
│                              ▼                                       │
│  ┌───────────────────────────────────────────────────────────────┐  │
│  2│                   Provider.Enrich()                           │  │
│  │  ┌─────────────────────────────────────────────────────────┐  │  │
│  │  │  1. EnsureClient() → dialOrSpawnAndInit()               │  │  │
│  │  │     └─ runPreflights → dialOrSpawn → initializeClient   │  │  │
│  │  │                  → WaitUntilReady (智能等待)             │  │  │
│  │  └─────────────────────────────────────────────────────────┘  │  │
│  │  ┌─────────────────────────────────────────────────────────┐  │  │
│  │  │  2. 多阶段语义增强流水线（串行执行，阶段内并发）          │  │  │
│  │  │     Phase 1: hover         → semantic_type 元数据       │  │  │
│  │  │     Phase 2: implementation → implements 边             │  │  │
│  │  │     Phase 3: callHierarchy → calls 边                   │  │  │
│  │  │     Phase 4: typeHierarchy → extends/overrides 边       │  │  │
│  │  │     Phase 4.5: defFallback → definition 降级提取        │  │  │
│  │  │     Phase 5: references    → 低置信边确认/补充          │  │  │
│  │  └─────────────────────────────────────────────────────────┘  │  │
│  └───────────────────────────────────────────────────────────────┘  │
│                              │                                       │
│                              ▼                                       │
│              LSP 服务端 (gopls / rust-analyzer / tsserver / ...)    │
└─────────────────────────────────────────────────────────────────────┘
```

---

## 连接管理

### 连接模式

| 模式 | 配置 | 说明 |
|------|------|------|
| **主动拉起** | `command` + `args` | 启动本地 LSP 子进程（默认模式） |
| **被动连接** | `connect.network` + `connect.address` | 连接已运行的 LSP 服务（TCP/Unix），可与 IDE 共享 |

### 连接生命周期

```
EnsureClient(workspaceRoot)
    │
    ├─ 连接存活？ → 直接返回
    │
    └─ 连接失效/不存在 → dialOrSpawnAndInit()
        │
        ├─ 1. runPreflights()     — 启动前预检（如 cargo check）
        ├─ 2. dialOrSpawn()       — 拉起子进程 or 拨号连接
        ├─ 3. installClientHooks() — 注册通知/请求回调
        ├─ 4. initializeClient()  — LSP initialize/initialized 握手
        └─ 5. WaitUntilReady()    — 智能等待后台索引完成
                └─ 监听 $/progress 通知 → 条件变量阻塞唤醒
```

### 智能等待机制

针对 rust-analyzer、jdtls 等需要后台索引的重量级 LSP：

1. **initDelay** — `initialized` 通知后的强制等待兜底（适配不发送进度通知的旧版 LSP）
2. **WaitUntilReady** — 监听 `$/progress` 通知的 `begin`/`end` 事件：
   - 收到 `begin` → 记录活跃任务 Token
   - 收到 `end` → 移除 Token，全部完成时通过条件变量唤醒等待协程
   - 超时由 `initTimeout` 控制（默认 10 秒）

### 断线重连

- LSP 服务端异常退出时，`request()` 自动检测并重连
- 重连后通过 `reopenCachedDocuments()` 恢复已打开的文档会话
- 重连计数通过 `reconnectCount` 原子计数器记录

---

## 多阶段语义增强流水线

### Phase 1: Hover — 语义类型元数据

为图中的可增强节点（function/method/type 等）查询 `textDocument/hover`，提取类型签名并写入节点 `semantic_type` Meta。

- 按文件分组并发处理，受 `maxParallel` 并发池控制
- 每个文件通过 `AcquireDoc/ReleaseDoc` 管理文档生命周期

### Phase 2: Implementation — 接口实现关系

遍历所有 interface 类型节点，调用 `textDocument/implementation` 查询实现该接口的所有类型，生成 `EdgeImplements` 边。

### Phase 3: Call Hierarchy — 调用关系

为 function/method 节点调用 `callHierarchy/incomingCalls` 和 `callHierarchy/outgoingCalls`，建立 `EdgeCalls` 边。

已知设计选择：

- **函数值引用**：`http.HandleFunc("/exec", execHandler)` 类调用仍记录为 calls 边（LSP 协议固有限制）
- **接口派发调用**：通过接口类型变量发起的调用可能产生冗余 calls 边（对接口实现遍历分析仍有价值）

### Phase 4: Type Hierarchy — 类型层级关系

为 type/interface 节点调用 `typeHierarchy/supertypes` 和 `typeHierarchy/subtypes`，建立 `EdgeExtends`、`EdgeImplements`、`EdgeOverrides` 边。

### Phase 4.5: Definition Fallback — 定义降级提取

针对**不支持 Call/Type Hierarchy 的 LSP**（如 Pyright、Pyrefly），通过 `textDocument/definition` 查询未决边（unresolved）的目标定义，从而提取 calls 和 extends 边。

### Phase 5: References — 引用确认

遍历图中所有低置信度边（`Confidence < 1.0`），通过 `textDocument/references` 查询引用，确认已有边或补充新的 references 边。

---

## 文件结构

| 文件 | 职责 |
|------|------|
| `provider_types.go` | Provider 结构体定义、工厂方法、基础属性 |
| `provider_client.go` | 连接管理：拨号/拉起、握手初始化、智能等待、重连 |
| `provider_enrich.go` | Enrich 多阶段流水线编排入口 |
| `provider_request.go` | LSP 方法封装：Definition/Hover/FindImplementations/FindReferences |
| `provider_actions.go` | LSP 操作封装：CodeActions/ExecuteCommand/ApplyWorkspaceEdit |
| `provider_supports.go` | LSP 能力检查（静态声明 + 动态注册） |
| `provider_preflight.go` | 启动前预检任务（如 cargo-check） |
| `provider_default.go` | 内置 LSP 服务默认配置索引 |
| `provider_docs.go` | 文档管理：打开/关闭/版本跟踪 |
| `spec_index.go` | 文件扩展名 → LSP 服务配置 路由索引 |
| `runtime.go` | 文档句柄运行时管理（AcquireDoc/ReleaseDoc） |
| `node_locator.go` | 节点定位器（文件路径 + 行号范围 + 名称匹配） |
| `enrich_phase_hover.go` | Phase 1: hover 实现 |
| `enrich_phase_impl.go` | Phase 2: implementation 实现 |
| `enrich_phase_calls.go` | Phase 3: call hierarchy 实现 |
| `enrich_phase_types.go` | Phase 4: type hierarchy 实现 |
| `enrich_phase_def_fallback.go` | Phase 4.5: definition fallback 实现 |
| `enrich_phase_refs.go` | Phase 5: references 实现 |
| `enrich_edges.go` | 边辅助操作（查找/匹配/添加） |
| `utils.go` | 通用工具函数 |
| `stub_claim.go` | 边声明辅助 |
| `lsp_server_base.go` | LSP 服务端基础配置（平台相关） |
| `lsp_server_other.go` | LSP 服务端扩展配置（非标准平台） |

---

## 支持的 LSP 服务

`DefaultLSPConfigs()` 内置以下语言服务的标准配置：

| 语言分组 | 配置变量 | 主要 LSP 服务 |
|---------|---------|-------------|
| Go | `DefaultGoLSPServers` | gopls |
| JavaScript/TypeScript | `DefaultJsTsLSPServers` | typescript-language-server, deno |
| Python | `DefaultPyLSPServers` | pyright, pyrefly, jedi |
| Rust | `DefaultRustLSPServers` | rust-analyzer |
| C/C++ | `DefaultCLangLSPServers` | clangd |
| Java | `DefaultJavaLSPServers` | jdtls |
| Kotlin | `DefaultKotlinLSPServers` | kotlin-language-server |
| PHP | `DefaultPhpLSPServers` | intelephense, phpactor |
| C# | `DefaultCsharpLSPServers` | omnisharp, csharp-ls |
| Ruby | `DefaultRubyLSPServers` | solargraph, ruby-lsp |
| Swift | `DefaultSwiftLSPServers` | sourcekit-lsp |
| Lua | `DefaultLuaLSPServers` | lua-language-server |
| Haskell | `DefaultHaskellLSPServers` | haskell-language-server |
| Elixir | `DefaultElixirLSPServers` | elixir-ls |
| OCaml | `DefaultOCamlLSPServers` | ocamllsp |
| Zig | `DefaultZigLSPServers` | zls |
| HCL | `DefaultHclLSPServers` | terraform-ls |
| YAML | `DefaultYamlLSPServers` | yaml-language-server |
| JSON | `DefaultJSONLSPServers` | json-language-server |
| Bash | `DefaultBashLSPServers` | bash-language-server |

---

## 如何使用

### 通过 Manager 自动注册（推荐）

```go
import (
    "github.com/winezer0/semantic/semmgr"
    "go.uber.org/zap"
)

logger, _ := zap.NewDevelopment()
mgr := semmgr.NewManager(semmgr.DefaultConfig(), logger)
mgr.RegisterBuiltinProviders() // 自动注册所有内置 LSP Provider

results, err := mgr.EnrichAll(graph, roots)
```

### 手动创建单个 LSP Provider

```go
import (
    "github.com/winezer0/semantic/lspprovider"
    "github.com/winezer0/semantic/semtypes"
    "go.uber.org/zap"
)

logger, _ := zap.NewDevelopment()

// 方式一：直接创建
p := lspprovider.NewProvider("gopls", []string{"serve"}, []string{"go"}, 10, logger)
p.EnsureClient("/path/to/repo")
result, err := p.Enrich(graph, "/path/to/repo")

// 方式二：通过配置创建
cfg := &semtypes.LSPProviderConfig{
    ProviderConfigEntry: semtypes.ProviderConfigEntry{
        Name: "gopls", Priority: 1, Enabled: true,
    },
    Command: "gopls", Args: []string{"serve"},
    Languages: []string{"go"}, MaxParallel: 10,
}
p := lspprovider.NewProviderFromConfig(cfg, logger)
```

### 被动连接模式（与 IDE 共享 LSP）

```go
cfg := &semtypes.LSPProviderConfig{
    ProviderConfigEntry: semtypes.ProviderConfigEntry{
        Name: "gopls", Enabled: true,
    },
    Languages: []string{"go"},
    Connect: &semtypes.ConnectConfig{
        Network:         "tcp",
        Address:         "127.0.0.1:4389",
        FallbackSpawn:   true, // 连接失败时降级为本地拉起
    },
}
p := lspprovider.NewProviderFromConfig(cfg, logger)
```

### 独立 LSP 方法调用

除 Enrich 流水线外，可直接调用单个 LSP 方法：

```go
// 查询定义
locations, err := p.Definition(repoRoot, "main.go", 42, 10)

// 查询引用
refs, err := p.FindReferences(repoRoot, "main.go", 42, 10, false)

// 查询实现
impls, err := p.FindImplementations(repoRoot, "iface.go", 10, 5)

// 查询悬停信息
hover, err := p.Hover(repoRoot, "main.go", 42, 10)

// 能力检查
if p.Supports("textDocument/implementation") {
    // 该 LSP 支持 implementation 查询
}
```

### 文档句柄管理

```go
handle, err := p.AcquireDoc(repoRoot, "path/to/file.go")
if err != nil {
    return err
}
defer p.ReleaseDoc(handle)

// 通过句柄执行 LSP 操作
err = p.WithDoc(repoRoot, "path/to/file.go", func(doc *lspprovider.DocHandle) error {
    // 使用 doc.URI 发起 LSP 请求
    return nil
})
```

---

## 关键配置参数

| 参数 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `command` | string | — | LSP 服务端可执行程序名 |
| `args` | []string | — | 启动参数（如 `["--stdio"]`） |
| `languages` | []string | — | 支持的语言标识列表 |
| `maxParallel` | int | 10 | 最大并发 LSP 请求数 |
| `initDelay` | int (秒) | 0 | 初始化后强制等待时间（兜底） |
| `initTimeout` | int (秒) | 10 | 等待后台索引完成的超时 |
| `env` | []string | — | 子进程环境变量（格式 KEY=VALUE） |
| `connect` | *ConnectConfig | nil | 被动连接配置（TCP/Unix） |
| `alternativeCommands` | []ServerAlt | — | 备用可执行程序列表 |

---

## 依赖

| 组件 | 说明 |
|------|------|
| LSP 服务端二进制 | 根据目标语言安装（gopls / tsserver / rust-analyzer 等） |
| `lspclient` 子包 | JSON-RPC 通信客户端（同仓库内 `lspclient/`） |
| `lspuri` 子包 | URI ↔ 本地路径映射 |
| `lspstrategy` 子包 | LSP 请求策略（并发控制、重试策略） |
| `health` 子包 | 健康检查执行器 |
