package semtypes

// LSPHelper is used by cross-file resolvers during the parsing phase to drive LSP semantic queries.
// The resolver first calls this interface to query TS/JS/JSX/TSX related reference edges, then falls back to AST/name heuristic matching;
// letting the fully type-aware compiler (tsserver) handle scenarios that heuristic rules cannot correctly identify:
// barrel re-exports, declaration merging, type narrowing dispatch, JSX components as call sites, and other complex scenarios.
//
// The interface is defined in the resolver package so that the resolver does not depend on the lsp package at compile time,
// breaking circular dependencies. The indexer constructs a concrete implementation of the interface
// (generally wrapping *lspprovider.Provider), injecting it via Resolver.SetLSPHelper.
// The resolver calls this interface synchronously during the resolveEdge process;
// the interface implementation must handle serial rate limiting for tsserver requests and set single-call timeouts,
// ensuring that a hung language server does not block the entire reference resolution flow.
type LSPHelper interface {
	// SupportsPath checks whether this helper can handle queries for the file corresponding to relPath.
	// Implementation generally matches by file extension; returns false to let the resolver skip LSP query logic and use fallback.
	SupportsPath(relPath string) bool

	// Definition queries the definition location for the identifier name at the specified file and line.
	// Returns the repository-relative path of the definition and the definition line (1-based);
	// ok = false when service is unavailable, request times out, or definition is not found.
	// The caller is responsible for matching the returned file + line number to graph database nodes.
	Definition(relPath string, oneBasedLine int, name string) (defRelPath string, defOneBasedLine int, ok bool)
}
