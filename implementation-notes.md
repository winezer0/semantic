# Implementation Notes

- 2026-07-18: LSP enrichment definition/reference fallback requests use bounded provider concurrency and apply graph mutations sequentially, preventing large unresolved-target sets from serially exceeding integration-test timeouts. Go LSP defaults to direct stdio startup instead of `-remote=auto` for reliable test initialization.
