package semtypes

import (
	"context"

	"github.com/winezer0/parser/memstore"
)

// RepoScopedProvider is an optional extension interface that Providers can selectively implement.
// When implemented, the semantic enrichment additionally receives a repository prefix identifier to use alongside the repo root.
// Multi-repo backend scenario: the shared graph database stores file nodes for all repositories;
// different repositories may have identical relative file paths. If the service only filters nodes by file path,
// path conflicts occur. The repository prefix restricts processing to only the current repository,
// no longer relying on local file existence for differentiation (path conflicts would cause this approach to fail).
// Manager dispatch logic:
// 1. Service implements this interface → calls EnrichRepo with repo prefix (empty string in single-repo mode)
// 2. Not implemented → degrades to base interface Enrich
type RepoScopedProvider interface {
	EnrichRepo(ctx context.Context, g memstore.ContextStore, repoPrefix, repoRoot string) (*EnrichResult, error)
}
