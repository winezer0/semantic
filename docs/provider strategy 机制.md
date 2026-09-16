# LSP 扩展策略设计 — 待完善项

> 状态：框架已搭建，Provider 特化策略待实现  
> 核对日期：2026-09-16

---

## 一、当前已完成

### 1.1 LSP 策略包（`semantic/lspstrategy/`）

| 文件 | 内容 | 状态 |
|---|---|---|
| `strategy.go` | `SemanticStrategy` 接口、`ReferenceContext`、`ClaimContext`、`TypeRelationContext`、`Register`、`Resolve` | ✅ |
| `default.go` | `DefaultStrategy` 通用兜底策略（保守逻辑，不 promotion） | ✅ |
| `strategy_test.go` | 默认策略单元测试 | ✅ |

### 1.2 SCIP 策略包（`semantic/scipstrategy/`）

| 文件 | 内容 | 状态 |
|---|---|---|
| `strategy.go` | `SCIPStrategy` 接口、`Register`、`Resolve` | ✅ |
| `default.go` | `DefaultStrategy` 通用兜底策略 | ✅ |
| `go_strategy.go` | `GoStrategy` scip-go 索引器特化策略 | ✅ |

### 1.3 enrich 层接入

- `semantic/lspprovider/enrich_edges.go` 的 `applyReferenceLocations` 和 `applyImplementationLocations` 已通过 `strategy.Resolve()` 调用策略层
- `enrich_phase_calls.go` / `enrich_phase_types.go` 也已接入

---

## 二、待实现：Provider 特化策略（核心价值）

### 2.1 LSP Provider 策略

当前未注册专用 LSP 策略的 Provider 走 `DefaultStrategy`；SCIP 已有通用策略和
`scip-go` 专用策略。clangd、typescript-language-server、pyright 等仍需按实际
Provider 输出补充专用解释规则。

| 优先级 | 策略 | 目录建议 | 核心能力 |
|---|---|---|---|
| **P0** | `clangd` | `lspstrategy/clangd/clangd.go` | references→calls 提升；callHierarchy 不可用时 definition+references fallback；提供 function/method ExpectedKinds hint + owner hint |
| **P0** | `typescript-language-server` | `lspstrategy/typescript/typescript.go` | extends/implements 位置重分类；monorepo/tsconfig path mapping 结果归一化 |
| **P1** | `intelephense` | `lspstrategy/intelephense/intelephense.go` | references 重分类和 fallback |
| **P1** | `phpactor` | `lspstrategy/phpactor/phpactor.go` | definition/implementation 精确确认 |
| **P1** | `pyright` | `lspstrategy/pyright/pyright.go` | Python 类型推断增强的边分类 |
| **P2** | `jdtls` | `lspstrategy/jdtls/jdtls.go` | Java 接口/实现关系识别 |
| **P2** | `omnisharp` | `lspstrategy/omnisharp/omnisharp.go` | C# 类型层级与 impl 识别 |

### 2.2 SCIP 索引器策略

| 优先级 | 策略 | 目录建议 | 核心能力 |
|---|---|---|---|
| **P2** | `scip-typescript` | `scipstrategy/typescript/typescript.go` | TS 符号格式解析、relationship 解释 |
| **P2** | `scip-python` | `scipstrategy/python/python.go` | Python 符号角色推断 |
| **P3** | `scip-java` | `scipstrategy/java/java.go` | Java 外部符号处理 |
| **P3** | `scip-dotnet` | `scipstrategy/dotnet/dotnet.go` | C# 符号前缀与关系字段差异 |

---

## 三、待实现：工程细节

### 3.1 目录结构确认

设计建议按 Provider 拆分子包。当前两个策略包均为单包（`lspstrategy/`、`scipstrategy/`），新增 Provider 策略时需确认组织方式：

- 方案 A：单目录下多文件（`lspstrategy/clangd.go`）—— 简单，适合策略逻辑较少的 Provider
- 方案 B：拆子包（`lspstrategy/clangd/clangd.go`）—— 适合逻辑复杂、需要多个文件的 Provider

**建议**：先按方案 A 实现，逻辑膨胀时再拆子包。

### 3.2 配置绑定

设计建议在 `LSPProviderConfig` 中新增 `StrategyName` 字段，让用户可显式配置 Provider 使用的策略名称。当前该字段尚未添加。

```go
// 待添加到 LSPProviderConfig
Strategy string `mapstructure:"strategy" yaml:"strategy,omitempty"`
```

### 3.3 单元测试

每个新增策略必须配套 `_test.go` 文件，遵循现有测试规范：
- 测试数据硬编码，不读取外部文件
- 覆盖正常场景、边界值、异常分支
- 使用表驱动测试 + `t.Run()` 分子测试

---

## 四、落地顺序建议

1. **clangd 策略** — 最能暴露 references→calls 差异，最能验证策略层价值
2. **typescript-language-server 策略** — 主流语言，extends/implements 重分类
3. 其他 LSP Provider 策略按使用频率逐个补充
4. SCIP 策略后置，按需补充

---

## 五、已完成 → 待完成 对照

| 设计文档章节 | 状态 |
|---|---|
| §3.1 目录结构：接口+注册表 | ✅ 完成 |
| §4.1 统一策略接口 `SemanticStrategy` | ✅ 完成 |
| §4.2 上下文对象 | ✅ 完成（额外加了 TypeRelationContext） |
| §4.3 策略注册中心 Register/Resolve | ✅ 完成 |
| §6.1 默认策略 | ✅ 完成 |
| §6.2 clangd 策略 | ❌ 待实现 |
| §6.3 TypeScript/JavaScript 策略 | ❌ 待实现 |
| §6.4 PHP 策略 | ❌ 待实现 |
| §6.5 Java/C#/Python/Rust 策略 | ❌ 待实现 |
| §7.4 SCIP 策略结构 | ⚠️ 接口完成，仅 GoStrategy 实现 |
| §5.1 配置绑定 | ❌ 待实现 |
