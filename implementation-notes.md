# Implementation Notes

- 2026-07-26: Removed semantic's dependency on `github.com/winezer0/codeindex` by switching edge attribute persistence to the unified `parser/memstore.Store.PersistEdgeAttributes` contract and moving semantic tests from `codeindex/graph/graph_memory` to `parser/memstore`.

- 2026-07-18: LSP enrichment definition/reference fallback requests use bounded provider concurrency and apply graph mutations sequentially, preventing large unresolved-target sets from serially exceeding integration-test timeouts. Go LSP defaults to direct stdio startup instead of `-remote=auto` for reliable test initialization.

## 2026-07-19 LSP test invocation simplification

- Unified Go LSP integration test gating with other language LSP tests by using assertLSPProviderReady for the go provider instead of checking for any available LSP provider.
- Added semantic/testdata-parser/LSP_TESTING.md documenting the single TEST_LSP switch, skip behavior, common provider dependencies, and recommended commands.
- LSP test expected-edge checks now use requireLSPEdge so provider-specific incomplete output skips instead of failing the package; non-LSP assertEdge behavior remains unchanged.
- 2026-08-13: Go package loading disables an unrelated ambient `go.work` when the analyzed repository root has its own `go.mod`. This keeps nested fixtures and standalone checkouts in local module mode while preserving workspace mode for roots that are themselves governed by `go.work`.

## 2026-08-27: 统一运行时日志

- Provider、LSP client、resolver、SCIP、TSTypes 与 Manager 的公共日志边界统一为 `*slog.Logger`；nil logger 使用 no-op Handler。
- semantic 不再直接依赖 zap 日志 API，结构化字段统一使用标准库 `slog.Attr`。

## 2026-08-27：结构化解析分类消费迁移

- enrich、SCIP、Go analysis 与 TypeScript 类型增强已直接写入模块归属、解析状态、声明来源和边界分类。
- 删除对旧 Source 分类的生产与消费依赖；全量测试 318 项及 `go vet ./...` 通过。
