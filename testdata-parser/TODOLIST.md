# 语义分析器逐 Provider 测试用例 TODOLIST

> 每个 (语言 × Parser) 组合一个独立测试文件 + 一份分析报告，方便排错。
> 所有断言通过 `basetypes.BuildNodeID` / `basetypes.ParseUnifiedNodeID` 生成，**禁止硬编码 ID 字符串**。

---

## 目录结构

```
testdata-parser/
├── TODOLIST.md                              ← 本文件
├── semantic_testdata_shared.go              ← 共享工具（ID 生成/解析、边 diff、报告输出）
├── semantic_testdata_go_lsp_gopls_test.go   ← Go + gopls (LSP)
├── semantic_testdata_go_scip_test.go        ← Go + scip-go (SCIP)
├── semantic_testdata_go_go_types_test.go    ← Go + go-types (GoAnalysis)
├── semantic_testdata_go_tstypes_test.go     ← Go + golang-types (TSTypes)
├── semantic_testdata_ts_lsp_test.go         ← TypeScript + tsserver (LSP)
├── semantic_testdata_ts_tstypes_test.go     ← TypeScript + typescript-types (TSTypes)
├── semantic_testdata_js_lsp_test.go         ← JavaScript + tsserver (LSP)
├── semantic_testdata_py_lsp_test.go         ← Python + pyright (LSP)
├── semantic_testdata_py_tstypes_test.go     ← Python + python-types (TSTypes)
├── semantic_testdata_java_lsp_test.go       ← Java + jdtls (LSP)
├── semantic_testdata_java_tstypes_test.go   ← Java + java-types (TSTypes)
├── semantic_testdata_kt_lsp_test.go         ← Kotlin + kotlin-language-server (LSP)
├── semantic_testdata_kt_tstypes_test.go     ← Kotlin + kotlin-types (TSTypes)
├── semantic_testdata_rs_lsp_test.go         ← Rust + rust-analyzer (LSP)
├── semantic_testdata_rs_tstypes_test.go     ← Rust + rust-types (TSTypes)
├── semantic_testdata_php_lsp_test.go        ← PHP + intelephense (LSP)
├── semantic_testdata_php_tstypes_test.go    ← PHP + php-types (TSTypes)
├── semantic_testdata_cs_lsp_test.go         ← C# + omnisharp (LSP)
├── semantic_testdata_cs_tstypes_test.go     ← C# + csharp-types (TSTypes)
├── semantic_testdata_cpp_lsp_test.go        ← C++ + clangd (LSP)
├── semantic_testdata_c_lsp_test.go          ← C + clangd (LSP)
└── reports/                                 ← 分析报告输出目录
```

---

## ID 生成规则（必须遵守）

```go
✅ 正确：通过 BuildNodeID 生成
expectedID := basetypes.BuildNodeID("main.go", 12, 0, basetypes.KindFunction, "execHandler", "main", "", nil)

✅ 正确：通过 ParseUnifiedNodeID 解析后比较字段
tn := basetypes.ParseUnifiedNodeID(nodeID)
require.Equal(t, "InterfaceImpl", tn.Name)
require.Equal(t, basetypes.KindType, tn.NodeKind)

❌ 错误：硬编码 ID 字符串
require.Equal(t, "NODE::[type]::[InterfaceImpl]::...", node.ID)
```

---

## 进度

| 语言 | LSP | SCIP | GoAnalysis | TSTypes |
| :--- | :-- | :--- | :--------- | :------ |
| Go | ✅ | ⬜ | ⬜ | ⬜ |
| TypeScript | ⬜ | — | — | ⬜ |
| JavaScript | ⬜ | — | — | — |
| Python | ⬜ | ⬜ | — | ⬜ |
| Java | ⬜ | ⬜ | — | ⬜ |
| Kotlin | ⬜ | ⬜ | — | ⬜ |
| Rust | ⬜ | ⬜ | — | ⬜ |
| PHP | ⬜ | ⬜ | — | ⬜ |
| C# | ⬜ | ⬜ | — | ⬜ |
| C++ | ⬜ | — | — | — |
| C | ⬜ | — | — | — |

图例：✅ 已有  ⬜ 待编写  — 不支持

---

## 优先级

| 优先级 | 任务 |
|:-------|:-----|
| P0 | 共享工具 + Go 测试（基础设施） |
| P1 | Java + Python 测试 |
| P2 | TS/JS/C++/C 测试 |
| P3 | 其余语言 |