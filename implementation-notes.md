# Implementation Notes

## 2027-01-01 Structured semantic target claims and replacements

The claim scorer obtains the destination's identity from the actual graph row. LSP, SCIP and syntax-driven enrichment use the same target reader, which obtains virtual identities from their edge facts. Existing legacy IDs remain usable while Parser production still emits them. Replacing an endpoint removes facts from the old target before committing the edge. A regression claims a native virtual method at an exact occurrence, verifies the stored native node target and rejects a missing native destination.

Targeted tests and vet passed for enrich, pathmatch, LSP, SCIP, syntax enrichment and Go analysis. Direct enrich and pathmatch coverage was 76.7% and 75.0%. Adding the four targeted production consumer suites to their coverage profiles measured 82.0% and 90.5% per package. Other direct package coverage ranged from 80.6% to 83.6%. External language-server integration across the entire fixture matrix was outside this run.

## 2027-01-01 Structured edge target matching

Claim scoring reads virtual endpoint identity from the edge projection. This preserves package, receiver and symbol facts for opaque endpoints on scored occurrence, candidate and searchable-target checks. Materialized graph nodes continue to provide their own identity fields.

## 2026-12-20 Qualified selected receiver identity

- Debugging the real go-sec-code SQLite/HTTP regression found parallel calls at the same source occurrence: compiler evidence targeted net/http.ResponseWriter.Write, while parser argument bindings still targeted gin.ResponseWriter.Write. The semantic adapter had discarded the selected receiver's package; exact receiver comparison therefore rejected the original stub and added a separate call. Preserve the selected receiver package independently of the promoted method's declaring package, and reuse existing semantic claims and downstream argument alignment. No Gin whitelist, source-line exception, extra dependency or query relaxation was added.
- Owner hints still use the selected receiver's declaration name; the authoritative receiver comparison retains its fully qualified identity. Same-named receivers from another package and a short name lacking the claimed package remain rejected. Existing legacy claims where both sides use the same short form remain covered.
- Boundary tests first reproduced identity loss for aliases, pointers to aliases and aliases to pointers. The existing selectedReceiverIdentity conversion now uses go/types.Unalias while peeling pointers. Named, generic-instance, anonymous and unknown types are covered. Generic conversion identifies the declaration only; it does not establish equivalent values, type arguments or data flow across instances. This does not claim complete parser-to-semantic alias or generic propagation.
- Enabling Full Value Flow alone did not repair the original regression and was reverted. With this fix, the unchanged real HTTP assertion retains 13 Write data paths instead of zero, while Command has 3 and Output has 2; unrelated formatter callers remain excluded. A separate real SQLite/HTTP regression with all Semantic providers disabled retains call/argument consistency and usable paths, without requiring compiler enrichment.
- Validation: go test ./goanalysis -count=1 -cover passed (82.1%); go vet ./goanalysis ./enrich passed. Earlier related enrich tests passed at 76.2% coverage, an unchanged shortfall. CodeIndex's complete flowhttp package and targeted SQLite reopen/debug parity regressions passed. Its ResolverRuleRevision is raised to 130 to reject older graph identities. No model API, race run, workspace-wide acceptance, merge or push was performed.

## 2026-12-01 JS/TS and PHP LSP readiness

- Reverse JSON-RPC requests must include result:null on successful nil results. Omitting it caused typescript-language-server to exit after workDoneProgress/create. Results are now marshaled explicitly; non-JSON results return an internal error. Wire tests cover null, values, errors and panics.
- TypeScript discovery belongs to typescript-language-server, which resolves local or bundled TypeScript. Requiring a separate tsserver PATH shim incorrectly rejected the installed Mason package. The existing handshake remains the readiness check; the shared JS fixture now has an explicit jsconfig.json.
- Manager selection filters missing executables before priority comparison, so absent phpactor no longer shadows installed intelephense. It does not mask failed health checks or switch away from a discoverable but unhealthy preferred provider. Integration readiness uses ProviderForLanguage, matching actual execution.
- The lightweight health probe no longer advertises workspace/configuration, which it does not implement. Intelephense requested it and exited on method-not-found. Full providers retain their configuration handler.
- The downloaded Phpactor PHAR was rejected by its mandatory posix extension check on Windows PHP 8.2.9. Repeating installation or bypassing its requirement is not a fix; use the already configured Intelephense candidate on this host. No PHP global configuration changes are needed.
- JS inheritance and TS/PHP implementation checks require exact endpoint identity, LSP origin and provider evidence. Accept both existing LSP evidence forms, lsp_dispatch and lsp_resolved: implementation lookup may confirm dispatch first, while definition fallback or a later pass upgrades it to exact resolution. Requiring only one form caused valid TS results to fail depending on phase completion; AST-only evidence remains rejected.
- Race coverage for lspclient and health/lspcheck is measured jointly with -coverpkg=./lspclient,./health/lspcheck and a merged profile: package coverage is 82.4% and 95.7%, respectively. semmgr is 86.7% and lspprovider is 83.2%. Standalone lspclient tests alone cover 64.0%; transport integration coverage comes from health lifecycle tests.


## 2026-12-01 Go LSP environment and integration assertions

- Go LSP startup and health checks share the internal goenv root policy with compiler package loading: use a local go.work, otherwise disable inherited workspace selection for a module root. Explicit provider GOWORK settings take priority; process-global environment and other languages are unchanged.
- The shared internal package owns workspace selection only. LSP provider configuration remains in lspprovider and Go package loading remains in goanalysis.
- Enabled LSP tests now fail on enrichment errors, empty results and missing required edges. TEST_LSP_STRICT=1 also overrides short-mode skipping for every language; unavailable providers still skip only outside strict mode.
- Regression coverage checks module/workspace/plain roots, explicit overrides, immutable environments and subprocess failure behavior for all three assertion cases.


## 2026-12-01 Rust LSP implementation occurrences

- rust-analyzer returns `InterfaceImpl` at zero-based line 7 in the impl header, while its type declaration occupies source lines 4–6. Type hierarchy returns method-not-found on this host. Definition fallback already resolves the trait on the current baseline; the historical final missing edge was not reproduced.
- Rust implementation results now confirm a unique existing AST `implements` occurrence by exact file, returned line range and trait name (or resolved target identity). They do not use the generic locator's nearby method/type heuristic. Missing or ambiguous facts stay unchanged; external traits work when LSP confirms an existing local impl fact.
- The existing atomic `ReplaceAndConfirmEdge` operation preserves occurrence metadata and avoids adding a second relationship. No new package or public API is introduced; the additional file belongs to the existing LSP graph enrichment responsibility.
- Rust integration now fails on missing edges, enrichment errors, incorrect origin/provider evidence or duplicate occurrences. It logs protocol responses in test output and removes only Cargo.lock files absent before the run. `TEST_LSP_STRICT=1` enables integration and turns provider availability/health skips into failures; it also overrides Rust short-mode skipping.
- Diagnostic source reads must use the fixture file before documents are opened. `Provider.GetSource` is a cache lookup and may return empty data before acquisition; using it caused an invalid diagnostic column and later an out-of-range diagnostic read during development. The fixture reader now validates line and identifier presence.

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

## 2026-11-28 Go semantic occurrence stability

- Compare all persisted edge fields except SQLite's insertion ID across the six retained performance databases, normalizing only JSON object-key order. B1/B2 differ by 6,255 versus 6,250 complete rows, despite only five rows of net count difference; all six share 121,580 complete rows. Differences include semantic promotion and the retained locations of repeated references/calls, not merely harmless row ordering.
- Go processReferences used endpoint/kind-only existing-edge lookup while iterating go/types Uses maps. A missing-edge regression proves three calls and two reads collapse to two randomly located semantic rows. Replace that lookup with the existing occurrence-aware FindMatchingEdgeAt, retain each file/line/column, and process compiler maps in source order. Use the entire callee expression's position for selector calls, matching parser coordinates.
- Internal stub claims now use the existing exact-site claim contract with file and column. Definition attribution checks name, expected kinds and declaration line, using an exact column to disambiguate same-line declarations; ambiguous candidates remain unclaimed instead of selecting graph iteration order. Constant definitions include the existing constant node kind. These remain Go provider responsibilities, using shared matching/mutation rules without a second store implementation or global cache.
- The first targeted package run exposes two outdated fixtures: a pre-seeded call without occurrence fields and a type node placed on the method's line instead of the type declaration's actual line. Correct their source coordinates and retain all confirmation/implementation assertions. Targeted goanalysis/enrich tests and race pass, related vet passes, and CodeIndex semantic/contract tests pass. Red regression artifacts: TEMP/codeindex-occurrence-red-wy8ro9kx; corrected package run: TEMP/codeindex-occurrence-regression-v9tgaa6h; race: TEMP/codeindex-occurrence-race-gjnlv2t5.
- ResolverRuleRevision is incremented to 120 in CodeIndex so prior semantic decisions require rebuilding. Three fresh real-target databases under TEMP/codeindex-occurrence-acceptance-s2hbra4f contain the same 164,257 complete persisted edge rows (all 18 fields excluding SQLite insertion ID, JSON object-key order normalized only). Intersection and union are both 164,257; pairwise differences are zero. Their 34,734 node ID sets also match; this is not a claim of byte-identical node metadata or determinism for every project.
- The same frozen 363-file manifest remains unchanged. Summary counts remain 270 files / 34,046 nodes / 112,439 edges / 20 resolver passes; summary counts are distinct from final persisted rows. All quality mappings match: 131 success / 139 partial / zero failures, value_definition_missing=5,921, value_binding_budget=1, stage_disabled=270, one truncated file. Those extraction gaps remain unresolved. Both critical route/handler/service relationships preserve exact file/line/column, ast_resolved origin and evidence 48.
- Relative to old O3, references increase by 19,065, reads by 12,326, calls decrease by 359 and type_candidate by five. Repeated use sites are retained; selector call positions and exact stub resolution change the call rows, and corrected definition attribution changes type candidates. A sampled removed selector-name call at models/aaa.go:102:9 survives at full-expression column 5. The sole new node ID is the external bufio.Writer.Write method. Old incorrect complete edges are not treated as an invariant.
- R1/R2/R3 take 298.589 / 295.416 / 323.769 seconds with 75% CPU and 12 GiB commit limits. These are correctness repeats with overlapping diagnostic/validation work, not controlled performance comparisons. Candidate binary SHA256 is 8c968dcc075b5a92f6d62b5fd25f47966a04c7e537fec3d80d59da1e1dba87e3. Comparison program and output are retained under TEMP/codeindex-occurrence-acceptance-s2hbra4f and TEMP/codeindex-occurrence-edge-comparison-n3o25nde.
- Explicitly enabled TestIndexFile_IncrementalEnrichment_Go also passes (TEMP/codeindex-opt-in-9ixak58p). No full CodeIndex/module/workspace test suite is rerun this round, and the eight environment-limited symlink tests remain unchanged and excluded by the user's decision.
- R1 independently passes current analysis-contract validation and the original materialized AuditGraphContext path, exposed through a ContextReader-only wrapper so streaming dispatch is unavailable; launcher exit 0, 194.917 seconds. No production rules or persisted data are changed for this check. Artifacts: TEMP/codeindex-occurrence-materialized-audit-69i36nso. All three runs additionally pass normal internal checks; only R1 receives this extra materialized validation.
## 2026-11-28 Promoted method package attribution

- Full CodeIndex acceptance reproduces a missing Write data path with both the current candidate and a production-source overlay from the preceding commits. Gin ResponseWriter inherits net/http.ResponseWriter.Write. Exact semantic call confirmation rejects the lexical gin package, creates a second call, and leaves arg_of evidence attached to the earlier target.
- For a compiler-proven receiver method, retain exact source site and receiver compatibility while allowing the declaration package to differ from the lexical receiver package. Free-function claims retain module hints. Extend the existing promoted-receiver regression with a different lexical package. The real HTTP sink regression passes with the probe and the production fix. Go analysis/enrich package tests and race pass.
- CodeIndex ResolverRuleRevision advances to 121 to invalidate earlier graphs. Artifact labels include quality-flow-baseline-z2dwx44m, quality-inherited-probe-kw0ikavf and inherited-http-sof_gz3y. Full acceptance remains pending.

## 2026-11-29 Root lookup-state projection (H15)

- Start from f4ab008e on perf/go-stash-projection-h15. Replace the private stash's root packages.Package slice with ordered private Syntax/TypesInfo projections, retaining FileSet and root path. Clone each Syntax slice container, including nil/empty distinctions; preserve AST/type identities, root variants and nil slots. No public API, semantic revision, policy, dependency, extraction budget or resolver-pass change.
- Full original packages continue through all current enrichment stages. Only the later lookup cache changes ownership: ImportBindings gets imported identity from types.PkgName and LookupTypeAtLine uses Syntax/TypesInfo. Avoid retaining packages.Package.Imports directly without clearing loader objects. TypesInfo and FileSet still retain dependency type/position information; this does not promise complete dependency reclamation or a lower load-time peak.
- Preserve publication after successful load and before AcquireResolution. Failed loads keep the previous stash; a resolution-gate error or cancellation after successful loading still publishes the replacement as before. Project outside stateMu, replace the pointer under the existing lock, and allow existing readers to retain their old immutable stash. Do not strengthen the existing ambiguous relative-file lookup across different repository roots in this batch.
- Existing test files add exact AST lookup/oracle and line-directive parity, root order/test variants, full import fields and deduplication, Syntax ownership, replacement/root isolation, concurrent readers and load/gate/cancellation behavior. Reflection verifies concrete stash fields do not embed packages.Package; it is not a dynamic reachability or GC proof. goanalysis/semmgr normal and race each record 98 test/subtest passes, no failures/skips; vet passes. Related CodeIndex tests add 281 passes per mode. No full-module suite rerun; previous symlink-test exclusion remains unchanged.
- Complete frozen-target O13 verification matches historical O12: all 30 node columns/18 edge columns and multiplicities, 34,733 persisted nodes/164,145 edges, complete diagnostics, FTS, hashes/GC, FK/quick_check, exact source chains and 363 source hashes. Summary and quality remain 270 files/34,046 nodes/112,439 edges/20 passes, including 139 partial files, one budget truncation and 2,516 missing-definition diagnostics.
- Normal O13 Job commit peak is 2,778,886,144 versus 3,654,111,232 B (-23.95%); sampled working set/private peaks fall 17.62%/17.33%. Wall time is 231.377 versus 221.257 s (+4.57%) and sampled CPU 373.046875 versus 354.875 s (+5.12%). Retain for the measured memory benefit while reporting the observed time cost; do not claim faster indexing. Most resolver difference precedes semantic loading/projection: 98.939 versus 85.519 s; post-semantic is 34.489 versus 34.852 s. One historical comparison does not identify a causal time regression or universal memory gain.
- A separate explicitly instrumented worker P1 observes natural GC only, with Job high-water timestamps marked as observations. It is not the normal timing baseline and cannot explain historical H14's peak instant. Evidence is retained under TEMP/codeindex-h15, including source hashes/archive, tests, P1, O13, boundary analysis and complete verification. Candidate SHA256: 3979f009a049749008ca0213a2a9373ca8a3ca0c52bd3d9452fb3e1b0c5ada43. Complete local commit/main integration after documentation; no push and no unrelated module changes.

## 2026-11-30 Managed language-service lifetimes

- Semantic directly consumes processkit/processrunner; no CodeIndex import is introduced. The workspace includes ../processkit and Semantic retains a local ../../processkit replacement. The new interactive API requires that local checkout until the processkit change is released.
- StartStdio preserves raw protocol stdin/stdout under the same Handle that owns process-tree startup, cancellation, Wait and cleanup. Run output capture is not used as an LSP transport. SpawnTransport no longer calls exec.Start, exec.Wait or taskkill.
- Client Shutdown is shared by concurrent callers, bounds the shutdown/exit handshake, then interrupts I/O and joins transport cleanup. DialTransport never sends shutdown or exit to external services. Protocol and cleanup errors are joined.
- Health checks publish only after cleanup completes. Execution and cleanup have separate deadlines. A late or blocked custom factory retains a cleanup owner; deadline exhaustion is an explicit cleanup failure, never a successful result. Panic, initialized-notification failure and cancellation are covered by controlled regressions.
- Registration performs discovery only. Deep probes run after the existing graph-language filter, and on incremental paths before provider use. Empty graphs do not establish a requested language. Stats distinguishes unchecked from ready, error and unavailable.
- Probes coalesce per manager using hashed effective invocation/configuration, inherited environment and absolute workspace. Successful results expire after five minutes; failures retry after one second. Explicit invalidation uses a generation boundary so old owners cannot republish stale health. Manager Close joins probe owners.
- The reusable fixture is ../vulndemo/others/process-lifecycle/main.go; tests build it through an explicit relative source path. It covers raw stdio, LSP success/failure/ignored shutdown, late startup, launcher exit, descendant-held pipes, nested ownership and owner death. Core lifecycle regressions remain enabled in short mode because they are correctness gates.
- Windows native process creation uses the creation-time job-list attribute and a restricted inherited stdio handle list. A suspended-then-assign approach was rejected because owner death before assignment can leave an unowned suspended process. Native waits avoid relying on exec.Cmd internals after native creation.
- The following acceptance review records completion and remaining platform/distribution limits.

### Acceptance review

- Targeted Windows tests and race pass for lspclient, health and both health subpackages, semmgr and lspprovider; vet passes for the same packages. The real installed OmniSharp handshake test runs (not skipped) and passes in 2.65 seconds. The CodeIndex Go interface regression also passes with its existing integration tag. No whole-module/workspace test suite is run.
- Original package statement denominators are retained. Combined targeted coverage is health 55/57 (96.5%), cmdcheck 79/96 (82.3%), lspcheck 88/93 (94.6%), lspclient 223/255 (87.5%), semmgr 281/322 (87.3%), lspprovider 1187/1421 (83.5%). Profiles merge identical source blocks across test packages; they are not an average of package percentages. The direct complete lspprovider package run independently reports 83.2% before the last external-attachment assertion.
- At the user's explicit choice, expanded lspprovider tests cover public request responses/errors, reverse requests, capabilities, diagnostics, initialization, fallback definitions, references, occurrence coordinates, hierarchy direction, boundary matching and preflights. Shared declarations live in Vulndemo/others/lsp-provider; the process fixture remains the single reusable lifecycle implementation. Existing implementation-edge metrics may increment confirmation again on a repeated query; regression asserts duplicate-free persisted edges and does not change that preexisting counting policy.
- Review found cargo-check still bypassed process management. It now uses the same Handle with a two-minute execution deadline and independent twenty-second cleanup allowance. Captured error output remains bounded by processkit. Cleanup failure and execution failure are joined.
- The Windows creation-time Job implementation passes nested ownership, owner-kill, launcher-first-exit and fail-closed setup regressions. Nested Job tests apply only to Windows; Unix process groups are independent, not nested. Owner-death tests apply only to Windows/Linux. macOS/other Unix retain their existing explicit lack of automatic owner-death cleanup.
- Linux, macOS and FreeBSD processrunner cross-builds pass. Native runtime/race results for those platforms and remote CI publication remain unverified; Windows results are not a cross-platform runtime claim. Dependency listing finds no Semantic-to-CodeIndex or processkit-to-Semantic/CodeIndex imports.
- All Go commands use the fixed workspace gobuild/gomod cache directories. No process-name termination, disabled LSP, deleted regression, altered coverage denominator or full test run is used.
- Final controlled-test JSON reports 29 pass events, no failures or skips: TestLifecycle 4.37s, external provider health 1.97s, owned provider startup 2.31s and hierarchy pipeline 0.03s. These small deterministic ownership gates stay enabled in short mode. The final real OmniSharp rerun passes in 2.42s; subsequent CIM inspection finds zero matching OmniSharp launcher/service processes.
- Changed/new Go source files stay below 500 lines. Existing large provider/processrunner packages retain their cohesive protocol/tree responsibilities; no artificial helper package, second tree implementation or CodeIndex lifecycle dependency is introduced.
- Spawn/Dial Stop is terminal even when it wins the race before Start. Dial startup and Stop share a lock and dialing has a ten-second bound. Constructor startup errors join transport cleanup; concurrent/repeated Stop and shared Handle waits remain safe.

## 2026-11-30 lifecycle follow-up review

- Provider shutdown is terminal. Close cancels preflight/readiness/delay work, reclaims a pending initializing client, then joins reconnectMu before closing the published client. Client snapshots use clientMu. Failed initialization cleanup and failed reconnect cleanup retain the client owner and error.
- Disconnected-session reset uses Abort rather than initiating a new handshake on an already failed protocol session. A cleanup failure prevents reconnect; original request and cleanup errors are joined. Cached-document replay failures are returned.
- Abort shares its first cleanup result across concurrent Abort/Shutdown callers. This prevents a cancellation helper from consuming the only close failure and a later Shutdown falsely reporting success.
- Progress waits use a bounded condition timer without a detached waiter. Init delay and cargo preflight observe the provider lifecycle context.
- SCIP indexing now uses processkit with the caller context, preserving command output and cancellation/deadline errors together with cleanup failures. Temporary index directories are removed after importing.
- New process fixture roles remain in ../vulndemo/others/process-lifecycle/main.go. Provider close/late-init/failed-cleanup and actual SCIP process regressions pass under race.
- Complete lspprovider package coverage is 83.0%; SCIP is 80.4%. Deduplicated combined targeted coverage: health 96.5%, cmdcheck 82.3%, lspcheck 95.7%, lspclient 87.1%, lspprovider 83.2%, semmgr 87.3%. The combined profile includes all source blocks, merged by source location rather than repeating denominators across test packages.
- Real TestCheckTimeout_OmniSharp_LSPHandshake passes without a skip in 2.08 seconds. External attachment, non-C# selection, cache invalidation/retry, nested Job and abnormal owner-exit regressions remain enabled.


## 2026-11-30 processkit v0.2.0 API consolidation

- Invocation owns Limits and HideWindow. Run, Start and StartStdio retain distinct execution contracts and share one internal lifecycle implementation. Removed the parallel startup entry points and their redundant options type; no compatibility shims remain.
- This supersedes the v0.1.10 positional-layout compatibility decision. Keyed Invocation literals are required when migrating positional literals; Runner and AsyncRunner method sets remain unchanged. Resource enforcement, fail-closed Windows Job creation, bounded cleanup and platform guarantees are unchanged.
- Parser, Semantic, CodeIndex and MGSAST require v0.2.0 with the existing adjacent-source replacements. API growth rules are recorded in the workspace AGENTS.common.md.
- Verification: go test ./lspclient ./health/cmdcheck ./health/lspcheck ./lspprovider ./scip ./semmgr -race -count=1 -timeout=180s and matching explicit-package vet PASS.

## 2026-11-30 processkit release follow-up verification

- Consumers select the fresh v0.2.1. v0.2.0 was retracted by processkit because a preexisting cached source identity differed from the tag. No tag rewrite or checksum bypass is a migration strategy.
- Health probes retain the 3-second command default and use the existing 10-second LSP startup default. Explicit CheckTimeout still controls the requested execution deadline. Shutdown uses a private call with its own 3-second bound rather than inheriting initialization remaining time; no parallel public API was introduced. The shared delayed-shutdown fixture proves that cleanup can complete after the execution budget expires.
- Actual Go/gopls, C#/OmniSharp and Python/Pyright project regressions PASS under race with SEMANTIC_REQUIRE_REAL_LSP=1; no server-unavailable skips. Actual parsers, task-language selection, single-flight cache reuse, document symbols and final Close are exercised using existing Vulndemo projects. JSON elapsed times were 4.67/12.28/4.86 seconds; this optional installed-server integration explicitly skips in short mode. Core fixture lifecycle gates remain enabled.
- Explicit-package race tests and vet PASS: health, health/cmdcheck, health/lspcheck, lspclient, lspprovider, scip, semmgr. Deduplicated cross-package coverage: 94.7%, 82.3%, 95.7%, 87.5%, 86.0%, 80.4%, 87.3%, respectively. No full workspace tests were run. Dependency listing confirms Semantic consumes processkit directly and does not import CodeIndex.
- Native candidate Windows/Linux/macOS verification passed in run 46366597876. Published v0.2.1 verification run 46367150970 passed Windows/Linux including independent consumers; macOS subsequently failed twice with EPERM during process-group cleanup. This remains an unresolved acceptance issue, not a successful cleanup. The immutable published tag is retained pending the user release-version decision.

- Darwin repair acceptance supersedes the preceding unresolved-EPERM status: processkit native Windows/Linux/macOS race and vet pass in run 46368605641; zombie-only cleanup and error-preservation tests pass five repeated Darwin race runs. Repair source is integrated without publishing a new version. The existing adjacent replacement uses the repair; downloaded v0.2.1 does not include it.

## 2026-11-30 published processkit v0.2.2 migration

- Select v0.2.2, published by the user, retaining the established adjacent-source replacement. The downloaded tag resolves to afd24f9cde7765a91c2994701bf5bd0a35ab4ed0 and includes the accepted Darwin group-exit repair; all local processrunner production Go sources match the released sources. No API adapter or parallel startup entry point was added.
- GOWORK=off go test -mod=readonly -race -count=1 -timeout=240s ./health ./health/cmdcheck ./health/lspcheck ./lspclient ./lspprovider ./scip ./semmgr and matching explicit-package go vet PASS. Semantic real-language tests require installed servers and did not use unavailable-server skips. Fixed workspace Go caches were reused. No full module/workspace tests were run.
## 2026-11-30 Isolate real LSP fixture workspaces

- TestRealProjectLifecycle copied standalone fixture modules into temporary roots but inherited the development workspace's absolute GOWORK. The Go provider then exceeded its 60-second context and failed shutdown. Reproduced the failure independently (73.76s), then set GOWORK=off within this test so language-server subprocesses use each fixture's own module.
- The same Go case passes in 5.53s after isolation. The complete real lifecycle test passes for Go, C# and Python (7.73s, 16.12s and 5.71s) with all original provider-selection, symbol and process-cleanup assertions. Targeted semmgr vet passes. No timeout increase, unavailable-provider skip or production change was needed.

## 2026-12-04 Public source columns at LSP and SCIP boundaries

- Public semantic `SourceCol` values use one-based UTF-8 byte columns. LSP advertises UTF-8/UTF-16/UTF-32, stores the server selection, and defaults an omitted selection to UTF-16. Position requests and persisted reference/call ranges convert at the adapter using the exact `didOpen` snapshot; disk edits while that snapshot remains open fail with a snapshot mismatch. Reconnect rebuilds position parameters after renegotiation and reopens the retained bytes.
- SCIP decoding retains index text-encoding metadata separately from each Document's range encoding, optional UTF-8 text, legacy ranges, and typed single/multiline ranges (typed wins). Explicit range encodings convert against Document text or a supported UTF-8 disk snapshot; unspecified encoding is never inferred from language/disk encoding and is accepted only when range endpoints map identically. Missing source/ambiguous range leaves the column unknown with a diagnostic; malformed explicit ranges fail. UTF-16 disk files without supplied Document text remain unsupported and are reported as unknown source.
- LSP `didOpen`/`didChange` reject invalid UTF-8 before JSON serialization, which would otherwise replace invalid bytes and make the server's text differ from the coordinate snapshot. SCIP source/encoding gaps are surfaced in `EnrichResult.Diagnostics` and stable `DiagnosticCounts`, in addition to structured logs when a logger is configured.
- `SCIPOccurrence.StartCharacter` names the raw protocol value; legacy `StartColumn` is deprecated because a context-free protocol character offset cannot be a public byte column. LSP `Position.Character` is documented as the negotiated protocol unit.
- Validation passed: targeted tests for `lspclient`, `lspprovider`, `scipclient`, and `scip`; race for `lspprovider`; vet for all four packages. LSP tests cover all three encodings, omitted/default and invalid values, request/response conversion, open-snapshot ownership and mismatch, and invalid ranges. SCIP tests cover wire decoding, source encoding separation, typed-range precedence, malformed wire data, path traversal, UTF-8/16/32 conversion, ambiguity and invalid ranges.

## 2026-12-04 SCIP occurrence range validation follow-up

- `RangePositions` now rejects unsupported shapes, negative coordinates, and reversed half-open ranges. SCIP enrichment validates every occurrence in each accepted document before definition/reference role branches, so definitions and documents without source snapshots cannot bypass raw range validation. Source-backed reference ranges still use the shared coordinate map for exact bounds and encoding checks.
- Regression coverage includes malformed definitions without source, out-of-range unspecified references with source, valid legacy three-value ranges, reversed ranges, nil occurrences, and encoding ambiguity. `go test ./scipclient`, `go test ./scip`, the corresponding package race tests, and `go vet ./scipclient ./scip` pass. Coverage is 67.7% for `scipclient` (with `RangePositions` at 100%) and 82.7% for `scip`.


## 2026-12-24 - Match AST calls by exact source occurrence

- Root cause: AST enrichment confirmed any edge to the same target, or retargeted a same-line/name edge, without checking its column or AST span. Caller lookup also ignored same-line callable/closure boundaries.
- Binder call facts now carry one-based UTF-8 columns and exact half-open spans. Confirmation/retargeting requires the same file, line, column and span; unknown evidence is not a wildcard. New call edges retain span and invocation identities. Caller lookup includes closures, uses full ranges, and rejects ambiguity. Line-only declaration metadata is applied only when unambiguous. Read errors propagate instead of becoming new evidence.
- Validation: complete tstypes tests passed (57 passing events), including real repeated Python calls on one/different lines, repeat enrichment, nested spans, callable boundaries, stronger conflicting evidence and cancellation. Package coverage 80.12%; scoped vet passed. No live provider/model or full workspace acceptance was run.

## 原生图身份迁移

SCIP 外部模块复用构造 ID 时的 ToNode 结构化字段，消除建完模块 ID 后再反解节点的往返。Semantic 类型候选排序从已保存边读取目标 ID，比较依据仍为原有证据优先级和稳定键。此变更为原生短 ID 切换准备消费端。

scip 完整包测试在独立工作树使用当前 vulndemo 提交，覆盖率 82.7%。enrich 完整包测试通过，覆盖率 76.1%，低于 80% 联合验收门槛。两包 go vet 通过。其他 Semantic 消费入口继续随 Parser 结构化目标迁移。

## 编译器类型候选读取图节点事实

- Go 定义绑定保存已匹配的结构化 Node。类型候选直接投影节点事实，去掉未使用的并行符号表和从目标 ID 反解字段的步骤。
- 首次原生短 ID 回归在候选边验证处失败，原因是通用边校验仍从源 ID 反解节点类型。修复后候选发布前批量读取权威源节点和已解析目标，使用结构化端点类型验证整个批次。直接使用候选的持久目标 ID，保持语义证据排序和槽位不变。缺失、错误类型和不一致的未解析身份在写入前拒绝。
- Go 内存原生 ID 用例覆盖参数和返回槽位以及真实编译器类型。goanalysis 和 enrich 正常模式包测试与 vet 通过，独立覆盖率 83.6% 与 77.0%。与 SQLite、Memory 和 graph_store 联合执行并按语句块合并后，enrich 覆盖率 81.4%。

## 原生端点语义绑定

- 符号匹配使用图节点和边身份事实。原生 ID 缺少结构化名称时，匹配结果视为符号未知。读取或替换虚拟目标前校验附带事实和身份一致性。
- 原生目标替换回归通过，覆盖损坏事实拒绝、缺少落库目标以及精确的原调用位置。普通模式联合验证 enrich、pathmatch、SCIP、Go 类型分析和 AST 类型提供方。按语句块合并后 enrich 为 81.9%，pathmatch 为 90.7%，相关 vet 通过。

## 已物化外部目标的编译器接管

- 精确调用点匹配从声明读取已经入库的外部目标，再应用原有名称、接收者、范围与冲突约束。解析过程保留原始调用出现身份。
- 回归覆盖编译器纠正外部候选、相同名称的竞争调用和旧格式读取。同优先级类型候选按现有稳定键比较。
- enrich、goanalysis、pathmatch 定向覆盖率按合并后的包语句分别为 80.9%、83.6%、86.0%。
