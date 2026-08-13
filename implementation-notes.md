# Implementation Notes

- 2026-07-26: Removed semantic's dependency on `github.com/winezer0/codeindex` by switching edge attribute persistence to the unified `parser/memstore.Store.PersistEdgeAttributes` contract and moving semantic tests from `codeindex/graph/graph_memory` to `parser/memstore`.

- 2026-07-18: LSP enrichment definition/reference fallback requests use bounded provider concurrency and apply graph mutations sequentially, preventing large unresolved-target sets from serially exceeding integration-test timeouts. Go LSP defaults to direct stdio startup instead of `-remote=auto` for reliable test initialization.

## 2026-07-19 LSP test invocation simplification

- Unified Go LSP integration test gating with other language LSP tests by using assertLSPProviderReady for the go provider instead of checking for any available LSP provider.
- Added semantic/testdata-parser/LSP_TESTING.md documenting the single TEST_LSP switch, skip behavior, common provider dependencies, and recommended commands.
- LSP test expected-edge checks now use requireLSPEdge so provider-specific incomplete output skips instead of failing the package; non-LSP assertEdge behavior remains unchanged.
- 2026-08-13: Go package loading disables an unrelated ambient `go.work` when the analyzed repository root has its own `go.mod`. This keeps nested fixtures and standalone checkouts in local module mode while preserving workspace mode for roots that are themselves governed by `go.work`.
