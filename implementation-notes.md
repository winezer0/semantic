# Implementation Notes

## 2026-09-15 Type candidate capacity diagnostics

- Candidate admission persists one shared capacity fact per provider, role, and return slot after deterministic bounded admission.
- Diagnostics report the complete input count, retained count, and overflow state without presenting the retained eight candidates as a complete set.
- Go compiler candidates use the shared `go_types` evidence source constant.

## 2026-09-05 Edge occurrence compatibility

- Semantic edge mutation continues to copy complete edge values and uses the shared `EdgeKey`, preserving `SourceCol` during replacement and reindexing.
- Semantic does not produce parser import bindings and adds no compatibility path for removed argument-position or imported-name call metadata.

## 2026-09-01: references 渐进具体化

- Go 显式变量、常量和命名结构体字段使用 `typed_as`；变量/常量语义增强优先归类为 `reads`，类型 fallback 引用补充 `RefContextType`。
- Semantic provider 使用候选边类型集合匹配已有 Parser 边，避免具体边被错误重复为 `references`；LSP/SCIP 对值节点优先使用 `reads`。
- 函数值保留 `references + RefContextCallback`，MyBatis 继续使用 `Via` 区分 include/resultMap；未新增 `includes` 等 Kind。
- 删除无生产调用的 `RefuteEdge` API 和无调用的模板组件扫描函数；继续使用语言 JSX 解析器已接入的 `renders_child`。
- Semantic 测试图统一使用 `ToNode.ToNodeID()` 生成 canonical 端点；LSP 接收者匹配改用结构化 `TypeName`，不再依赖旧式 ID 前缀。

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

## 2026-09-01：统一关系描述目录

- 关系分类的实现归属 parser/basetypes；semantic 不复制 family/layer 映射，仅通过 `EdgeKind` 消费统一关系语义。
- Topic/API 的契约关系继续使用 `provides/consumes`，发布与监听仅保留 `emits/listens_on` 事实证据。
- 本次为开发阶段 breaking change，不增加 semantic 侧旧 API 兼容层。
# 2026-09-07 Canonical external qualified identity

- Go type analysis and SCIP external symbols/modules normalize package, owner, symbol, and qualified-name fields before encoding IDs.
- SCIP node records now preserve the same name, package, virtual path, and qualified name encoded in their IDs across supported languages.
- Explicit semantic identities remain authoritative; derivation uses the shared parser external-target contract.
- Legacy parser target construction remains only as a non-persisted edge-claim lookup key and is documented at its use site.
## 2026-09-10 Structured type candidate output

- `enrich.AddTypeCandidate` persists semantic evidence through the parser-owned `basetypes.TypeCandidate` contract and never replaces parser declaration facts.
- Go compiler analysis emits resolved value candidates and position-aware return candidates from `go/types`; Semantic does not depend on CodeIndex.
- Return inference uses `type_candidate` with an explicit role and slot, never the declaration-only `returns` relation.

## 2026-09-10 Bounded semantic type candidates

- `enrich.AddTypeCandidates` is the canonical provider batch boundary. It validates, deterministically sorts, deduplicates, and limits each provider/source/role/return-position slot to eight candidates.
- Multiple semantic providers supporting the same logical type candidate are merged into one edge with a sorted provider evidence set; provider identity still scopes candidate admission limits.
- Bounded admission orders candidates by canonical evidence priority before stable tie-breaking. Logical duplicates retain their strongest evidence metadata, and rejected candidates are reported through run-level diagnostics.
- Go compiler candidate extraction lives in `provider_type_candidates.go`; the split keeps the provider orchestration file below the project size limit without introducing a new package boundary.
- Single and batch candidate writes share incremental admission. A stronger candidate displaces the weakest persisted candidate for that provider and slot; shared logical edges lose only the displaced provider attribution.
- Duplicate upgrades include structured target classification and accumulated resolution evidence, not only evidence metadata and origin.
- Occurrence-sensitive semantic enrichment matches calls and references by endpoint, kind, source file, and line. Structural relations such as implements and extends retain relation-level matching.
- Semantic rewrites remove concrete edges through complete `EdgeKey` identity; the broad endpoint-and-kind deletion API is not used for occurrence upgrades.
- Go compiler enrichment submits one batch and counts only newly persisted candidate edges, so repeated enrichment is idempotent in metrics and graph size.
- SCIP type-reference roles and LSP hover text do not prove a value's nominal type. They remain references or display metadata until a Provider exposes a structured type field; no heuristic candidate is generated.

## 2026-09-15 Go Analysis stub convergence

- Go Analysis selects the innermost function, method, or closure as the reference owner. Compiler objects claim a unique parser stub at the same source site before adding a new edge, preventing resolved/UNRS duplicates for package variables and external fields.
- Supported universe methods such as `error.Error` are materialized under the virtual Go `builtin` package; ordinary builtins such as `len` remain unmaterialized.
- Go Analysis test loading follows the indexer's include-tests policy. Synthetic test-package imports without repository file paths are excluded from persisted import bindings.
- Semantic confirmation clears provisional candidate collections while retaining semantic source and confirmed-target evidence.

## 2026-09-16 External selection identity

- Go Analysis indexes selector expressions once per package and preserves the selected receiver identity for external fields, avoiding package-level field nodes and quadratic selection scans.
- External symbol reuse remains structural: package, kind, receiver, and symbol must match. Compiler-confirmed promoted methods may refine a Fast Resolver receiver to the declaring interface.
- Parser-stub attribution uses source column, then source line, as bounded fallback tiers. Every tier must identify exactly one edge; ambiguous call sites remain untouched.
- Field declaration ownership is indexed once per `types.Package` for each enrichment run. Missing external package metadata is reported through the existing enrichment diagnostics.
- Strict call-site matching is implemented by the shared `enrich.ClaimBestStubCandidate` boundary. Its default scored behavior remains unchanged for LSP/SCIP; Go Analysis opts into exact-site and canonical-named-stub constraints.
- Compiler-proven interface method declarations bypass concrete-dispatch suppression, allowing embedded-interface calls such as `io.ReadCloser.Close` to refine to the actual `io.Closer.Close` declaration.

## 2026-09-20 1-based graph position boundary

- Go Analysis and import-binding facts preserve Go token columns as project 1-based columns.
- LSP request positions convert project columns back to protocol 0-based characters; LSP response/reference columns are converted into project columns before graph enrichment.
- SCIP range columns remain protocol 0-based internally and are converted to project 1-based columns at the graph edge boundary.

## 2026-09-16 Semantic claim diagnostics

- Exact-site claims expose stable failure codes without changing the existing resolution state or Origin model. Codes cover missing positions, ambiguous sites, receiver/owner/module conflicts, and symbol mismatches.
- Go Analysis publishes structured diagnostic counts for claim failures, missing source columns, and unavailable package metadata while retaining existing human-readable diagnostics.
- Provider duration remains the wall-clock performance contract through `EnrichResult.DurationMs`; no per-edge timer or persistent work queue was introduced.

## 2026-09-24 Portable semantic fixture root

- The `testdata-semantic` fixture root now derives from its source location rather than a machine-specific absolute path. Missing fixture roots fail explicitly instead of silently producing empty parser graphs and misleading provider failures. Complete semantic module tests pass with the shared `vulndemo/easy` samples.

## 2026-10-13 workspace 生命周期回归门禁

完整非 short 测试复现 LSP 文档生命周期用例的异步观测竞争：Enrich 返回和 Notify 写完不代表模拟服务端已记录最后一条 didClose，导致 opens=4/closes=3。测试增加同一有序传输上的请求响应屏障，再对完整通知日志做原有配对断言，不修改生产生命周期逻辑、不增加 sleep 或放宽断言。失败 hover 与正常多文件生命周期两用例连续 20 次通过；semantic 全模块正在重跑。

2026-10-13 最终状态：通知屏障修复后，semantic 完整非 short 测试及相关 vet 通过；全工作区四模块最终测试均通过。

## 2026-11-02 Go lexical reference classification

Compiler-proven local variables, parameters and local constants are lexical references. Fields and package-level storage remain reads. Confirmed parser read stubs are atomically reclassified with the existing exact edge mutation contract, preserving occurrence and semantic evidence; fresh semantic edges use the same object classification. This corrects false access gaps at production without suppressing query evidence. Resolver contract 79 invalidates previous semantic decisions.

## 2026-11-02 Provider coverage closure

Final W16 acceptance passed: complete semantic tests (25 tested packages), vet and whole-goanalysis race. Coverage is 835/1035 statements (80.7%) with the original denominator; the raw coverage profile is retained in W16-definition-attribution.

Compiler AST/type unit regressions now exercise cached type lookup, declaration forms and fallback type evidence, repository/path boundaries, default/renamed/dot/blank import identities, duplicate package loads, missing import evidence and toolchain health failure. No production behavior or coverage denominator was removed. Complete goanalysis tests passed v123 at 80.7% package statement coverage; final module and race checks are recorded separately.

- LSP line conversion now uses the public source-position boundary functions instead of inline arithmetic.

- SCIP line and column adaptation now shares named public position conversions and maps negative protocol positions to unknown. LSP requests retain zero-based protocol positions only inside the adapter boundary.
