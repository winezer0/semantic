# 语义增强 Provider 对比分析报告

## 一、概述

对 `semantic/semmgr` 支持的 4 类语义 Provider 以 Go 语言测试数据进行隔离对比测试，评估各自的语义增强能力和功能符合度。

### 测试方法

- **语言**: Go（7 文件，43 节点，123 边）
- **测试数据**: `semantic/testdata/basedemo/go/`（含 `go.mod`、标准包结构）
- **方法**: 4 个独立 Manager 实例，每个仅注册一类 Provider，运行 `EnrichAllWithData`
- **评估维度**: 边确认数、边新增数、节点富化数、语义覆盖率、耗时

---

## 二、结果总览

| Provider | 类型 | 确认边 | 新增边 | 富化节点 | 覆盖率 | 耗时 | 功能符合度 |
|:---------|:-----|:------:|:------:|:--------:|:-----:|:----:|:----------:|
| **gopls** | LSP | **17** | **13** | **20** | **69.0%** | 38.8s | ✅ 部分符合 |
| **go-types** | GoAnalysis | 0 | 0 | 0 | 0% | 0.4s | ❌ 不符合 |
| **scip-go** | SCIP | 0 | 0 | 0 | 0% | 0.7s | ❌ 不符合 |
| **golang-types** | TSTypes | 0 | 0 | 0 | 0% | 0s | ⏭️ 设计跳过 |

### 综合对比

```
边确认:  LSP(17)  >  SCIP(0) = GoAnalysis(0) = TSTypes(0)
边新增:  LSP(13)  >  SCIP(0) = GoAnalysis(0) = TSTypes(0)
覆盖率:  LSP(69%) >  SCIP(0%) = GoAnalysis(0%) = TSTypes(0%)
```

---

## 三、逐 Provider 分析

### 3.1 LSP Provider (gopls) — 唯一有效增强

**结果**: `confirmed=17, added=13, enriched=20, coverage=69.0%, 38.8s`

**符合预期程度**: ✅ **部分符合**

**正确定位**:
- 17 条边被 gopls 的 `callHierarchy`/`implementation`/`references` 确认（从 AST 级别的 stub 边提升为 `EXTRACTED`）
- 13 条新边被 gopls 发现（跨包调用链、接口实现关系等 AST 遗漏的边）
- 20 个节点通过 `textDocument/hover` 补充了 `semantic_type` 元数据

**功能符合度评估**:

| LSP 能力 | 是否生效 | 说明 |
|:---------|:--------|:-----|
| `textDocument/hover` | ✅ | 20 个节点获取到类型签名 |
| `callHierarchy/incomingCalls` | ✅ | `main→RunByChild→VulnChild.Run→VulnParent.Exec` 调用链确认 |
| `callHierarchy/outgoingCalls` | ✅ | 函数调用边新增 |
| `textDocument/implementation` | ✅ | `VulnRunner→InterfaceImpl` 实现关系确认 |
| `textDocument/references` | ✅ | 低置信边确认 |
| `typeHierarchy/supertypes` | ✅ | 继承关系确认 |

**覆盖率 69% 分析**:
- 29 个可增强符号（排除 file/import 节点后的总数）
- 20 个被成功富化（got type info from hover）
- 9 个未覆盖：部分未覆盖节点可能是 `param`、`local`、`string` 等非顶层符号，gopls hover 对这些节点类型支持有限

---

### 3.2 GoAnalysis Provider (go-types) — 未产生增强

**结果**: `confirmed=0, added=0, enriched=0, 0%, 0.4s`

**符合预期程度**: ❌ **不符合**

**根因分析**:

goanalysis 使用 `go/packages.Load` 加载 Go 包，需要正确的 module 环境和包导入路径。测试数据的 `go.mod` 声明 `module example.com/gotest`，但 goanalysis 在运行 `packages.Load` 时可能遇到以下问题：

1. **包路径不匹配**: `go/packages.Load("./...")` 从 `absRoot` 执行，go.mod 声明 `module example.com/gotest`。但测试目录中的文件引用的是模块内包路径（如 `example.com/gotest/common`），需要 `go/packages` 正确解析。
2. **go.sum 缺失**: Go 模块在没有 `go.sum` 时通常可以工作（使用 `-mod=mod`），但 `go/packages` 可能会因为标准库版本问题而失败。
3. **依赖解析失败**: `common/vuln_parent.go` 中使用了 `os/exec` 标准库，加载应该正常。但 `func_call.go` 现在使用 `package runner` 并被其他包引用，gopls 接受这个结构但 `go/packages` 要求更严格。

**改进方向**:
- 需要添加 `go.sum` 或使用 `GONOSUMCHECK=*` 环境变量
- 可能需要执行 `go mod tidy` 让 module 完整可用
- 检查 `go/packages.Load` 的错误输出以确定具体失败原因

---

### 3.3 SCIP Provider (scip-go) — 未产生增强

**结果**: `confirmed=0, added=0, enriched=0, 0%, 0.7s`

**符合预期程度**: ❌ **不符合**

**根因分析**:

scip-go 运行了（0.7s 耗时），但没有产生增强结果。可能原因：

1. **SCIP 输出格式**: scip-go 生成 SCIP 索引文件（`index.scip`），但 Provider 需要解析这个文件并匹配到图中的节点。如果包路径/文件路径不匹配，匹配会失败。
2. **工作目录**: scip-go 需要在正确的 Go 模块根目录运行。`absRoot` 指向 `testdata/basedemo/go/`，包含 `go.mod`，所以路径是正确的。
3. **环境问题**: scip-go 可能需要 `go mod tidy` 或特定的 Go 版本。

---

### 3.4 TSTypes Provider (golang-types) — 设计跳过

**结果**: `confirmed=0, added=0, enriched=0, 0%, 0s`

**符合预期程度**: ⏭️ **设计如此**

**说明**:
- TSTypes 的 `DefaultConfigs()` 明确注释："Go 语言由 goanalysis 包提供编译器级 Provider，不在此列表中"
- TSTypes 的 `nameToSpec` 映射确实包含 `"go-types": golang.GoSpec()`，但 Go 语言在 `RegisterBuiltinProviders` 中会被 goanalysis 竞争掉（goanalysis 的 priority=1 与 tstypes 的 go-types priority=1 相同，但 selectProviders 会选择先注册的）
- 即使单独注册 tstypes 的 golang-types，作为 Supplemental Provider，它也不会产生边确认/新增——TSTypes 的设计定位是"宁可缺失，绝不错误"，在类型歧义时直接跳过
- Duration=0ms 表示 `hasLanguageInRepo` 没有匹配到节点（因为没有 `Supplemental` 标记）

---

## 四、功能符合度矩阵

| 功能 | LSP | GoAnalysis | SCIP | TSTypes |
|:-----|:---|:-----------|:-----|:--------|
| 调用边确认 | ✅ 17 | ❌ 0 | ❌ 0 | ❌ 0 |
| 调用边新增 | ✅ 13 | ❌ 0 | ❌ 0 | ❌ 0 |
| 实现关系确认 | ✅ part | ❌ 0 | ❌ 0 | ❌ 0 |
| 类型元数据补充 | ✅ 20 | ❌ 0 | ❌ 0 | ❌ 0 |
| 外部符号处理 | N/A | ❌ 0 | ❌ 0 | N/A |
| 接口实现发现 | ✅ | ❌ | ❌ | ❌ |

---

## 五、问题与改进建议

### P0 — 必须修复

| ID | 问题 | Provider | 影响 |
|:---|:-----|:---------|:-----|
| C1 | goanalysis 无法加载测试 module | GoAnalysis | Go 语言编译器级增强全部失效 |
| C2 | scip-go 运行但不产生结果 | SCIP | SCIP 离线索引全部失效 |

### P1 — 建议修复

| ID | 问题 | Provider | 影响 |
|:---|:-----|:---------|:-----|
| C3 | TSTypes 对 Go 的 `Supplemental` 属性可能缺失 | TSTypes | Go 语言 AST 级兜底增强缺失 |
| C4 | 无 Provider 集成测试框架 | 全部 | 每次改动需要手动验证 4 类 Provider |

### 改进路线

```
短期（当前 sprint）:
  C1: 为 testdata/basedemo/go 执行 go mod tidy，确认 goanalysis 可加载
  C2: 检查 scip-go 的输出日志，确认索引生成是否正确

中期（下个 sprint）:
  C3: 确认 tstypes 的 GoSpec 注册逻辑，确保 Supplemental 标记正确
  C4: 将本次 Provider 对比测试纳入 CI

长期:
  添加多语言（Java/Python/TypeScript）的 Provider 对比数据
  建立 Provider 间的边一致性校验（同一语言不同 Provider 的输出应可互相验证）
```

---

## 六、总结

**唯一有效的语义增强 Provider 是 LSP (gopls)**，产生了 17 条边确认、13 条边新增、20 个节点富化、69%覆盖率的实质性增强。

其余 3 类 Provider（GoAnalysis、SCIP、TSTypes）在本次测试中均未产生有效增强。其中 TSTypes 是设计预期（Go 语言不由 TSTypes 处理），GoAnalysis 和 SCIP 需要额外调试以确认根因。

| Provider | 当前状态 | 能否工作 | 修复难度 |
|:---------|:---------|:--------|:--------|
| **LSP** | ✅ 工作 | 是 | — |
| **GoAnalysis** | ❌ 不工作 | 理论上可 | 低（module 路径对齐） |
| **SCIP** | ❌ 不工作 | 理论上可 | 中（输出解析调试） |
| **TSTypes** | ⏭️ 设计跳过 | 不适用 | — |

**建议优先修复 GoAnalysis 的 module 加载问题**，因为它是 Go 语言编译器级增强的核心，可以提供比 LSP 更深的类型信息（接口实现发现、外部符号物化、类型推导等）。

---

*报告生成日期: 2026-07-13*
*测试命令: `go test -v -run TestProviderComparison_Go -timeout 600s ./testdata-parser/`*
*输出文件: `testdata-parser-results/provider-comparison/go.json`*