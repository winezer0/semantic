package semmgr

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/semtypes"
)

// EnrichAll schedules all available semantic services to perform full semantic enrichment
// on the code relationship graph. Only the highest-priority available service runs per language.
//
// Primary service layer: all registered Providers (SCIP, go-typecheck, LSP, etc.)
// selectProviders() selects a single highest-priority service per language, mutually exclusive execution.
// Supplemental service layer: does not participate in mutual exclusion; all eligible supplemental
// services run after all primary services.
// Data characteristic: AST-level precision is weaker than compiler/LSP, generated edges do not
// overwrite existing EXTRACTED high-confidence relationships, serving only as supplemental fallback.
func (m *Manager) EnrichAll(ctx context.Context, g memstore.ContextStore, roots map[string]string) ([]*semtypes.EnrichResult, error) {
	if !m.config.Enabled {
		return nil, nil
	}
	// Build a map: language → best filtered service (sorted by config priority).
	// This includes all services pre-registered via RegisterProvider (SCIP, go analysis, LSP, etc.)
	langProviders := m.selectProviders()
	var results []*semtypes.EnrichResult
	// Iterate each language's optimal service and execute semantic enrichment.
	for lang, provider := range langProviders {
		if !provider.Available() {
			m.logger.DebugContext(ctx, "semantic provider unavailable, skipping",
				slog.String("provider", provider.Name()),
				slog.String("language", lang),
			)
			continue
		}
		var err error
		results, err = m.runEnrichForProvider(ctx, g, roots, lang, provider, results)
		if err != nil {
			return nil, err
		}
	}
	// Finally execute supplemental semantic services (SupplementalProvider), which do not
	// participate in language priority competition.
	for _, p := range m.providers {
		// Must be supplemental, available, and not disabled in config.
		if !semtypes.IsSupplemental(p) || !p.Available() || m.providerDisabled(p.Name()) {
			continue
		}
		langs := p.Languages()
		if len(langs) == 0 {
			continue
		}
		var err error
		results, err = m.runEnrichForProvider(ctx, g, roots, langs[0], p, results)
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// EnrichAllWithData creates a MemoryStore from node and edge slices and reuses EnrichAll
// to perform semantic enrichment. Provides a convenience API for external callers to pass
// graph data directly without implementing Store themselves.
func (m *Manager) EnrichAllWithData(ctx context.Context, nodes []*basetypes.Node, edges []*basetypes.Edge, roots map[string]string) ([]*semtypes.EnrichResult, error) {
	g := memstore.NewMemoryStore(nodes, edges)
	return m.EnrichAll(ctx, g, roots)
}

// runEnrichForProvider runs semantic parsing for a single provider across all repository roots
// and collects the results. Extracted as a standalone function so that both service types
// (pre-registered built-in services and LSP-routed services) in EnrichAll reuse the same
// logging and lastResults caching logic, eliminating duplicate code.
func (m *Manager) runEnrichForProvider(ctx context.Context, g memstore.ContextStore, roots map[string]string, lang string, provider semtypes.Provider, results []*semtypes.EnrichResult) ([]*semtypes.EnrichResult, error) {
	// Iterate all pending repositories.
	for repoName, repoRoot := range roots {
		start := time.Now()
		// Check if the repo root has graph nodes matching the provider's language; skip if not.
		hasLanguage, err := m.hasLanguageInRepo(ctx, g, provider, repoRoot)
		if err != nil {
			return nil, fmt.Errorf("inspect repository language %q: %w", repoName, err)
		}
		if !hasLanguage {
			m.logger.DebugContext(ctx, "semantic enrichment skipped — no matching language files in repo",
				slog.String("provider", provider.Name()),
				slog.String("language", lang),
				slog.String("repo", repoName),
			)
			continue
		}
		if err := m.checkProvider(ctx, provider, repoRoot); err != nil {
			return nil, err
		}
		m.logger.InfoContext(ctx, "semantic enrichment starting",
			slog.String("provider", provider.Name()),
			slog.String("language", lang),
			slog.String("repo", repoName),
		)
		// repoName is the key in the roots map; in multi-repo mode it carries the repo prefix.
		// MultiIndexer uses the repo prefix as the roots index; single-repo indexers pass their own PkgName().
		// Services implementing the RepoScopedProvider interface use this prefix to scope files
		// and only process the current repository's source code.
		var result *semtypes.EnrichResult
		// Type-assert whether the service implements the multi-repo isolation interface RepoScopedProvider.
		if rsp, ok := provider.(semtypes.RepoScopedProvider); ok {
			result, err = rsp.EnrichRepo(ctx, g, repoName, repoRoot)
		} else {
			// Standard service: pass only the repo root, no multi-repo isolation.
			result, err = provider.Enrich(ctx, g, repoRoot)
		}
		if err != nil {
			m.logger.WarnContext(ctx, "semantic enrichment failed",
				slog.String("provider", provider.Name()),
				slog.String("language", lang),
				slog.Any("error", err),
			)
			return nil, fmt.Errorf("semantic enrichment failed for %q: %w", repoName, err)
		}
		if result != nil {
			result.DurationMs = time.Since(start).Milliseconds()
			results = append(results, result)
			m.mu.Lock()
			m.lastResults[provider.Name()] = result
			m.mu.Unlock()
			m.logger.InfoContext(ctx, "semantic enrichment complete",
				slog.String("provider", provider.Name()),
				slog.String("language", lang),
				slog.Int("confirmed", result.EdgesConfirmed),     // Number of confirmed trusted relationship edges.
				slog.Int("added", result.EdgesAdded),             // Newly added code relationship edges.
				slog.Int("refuted", result.EdgesRefuted),         // False-positive edges removed.
				slog.Int("nodes_enriched", result.NodesEnriched), // Total nodes supplemented with semantic metadata.
				slog.Float64("coverage", result.CoveragePercent), // Code semantic coverage percentage.
				slog.Int64("duration_ms", result.DurationMs),
			)
		}
	}
	return results, nil
}

// EnrichFile performs incremental semantic enrichment for a single file change
// (triggered by file watcher).
func (m *Manager) EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	// If global enrichment is disabled or auto-enrich on watch is off, return without processing.
	if !m.config.Enabled {
		return nil, nil
	}
	// Get the best primary service for each language (built-in SCIP/go-typecheck, etc.)
	langProviders := m.selectProviders()
	// Determine the file's programming language via its associated code nodes.
	nodes, err := memstore.ReadFileNodesStrict(ctx, g, filePath)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, nil
	}
	lang := nodes[0].Language
	var primary *semtypes.EnrichResult
	var primaryErr error
	// If a primary service exists for this language, run incremental file enrichment.
	if provider, ok := langProviders[lang]; ok && provider.Available() {
		if err := m.checkProvider(ctx, provider, repoRoot); err != nil {
			return nil, err
		}
		primary, primaryErr = provider.EnrichFile(ctx, g, repoRoot, filePath)
	}
	// Run supplemental services for this language (same rules as EnrichAll: no priority competition, all run).
	for _, p := range m.providers {
		// Skip if not supplemental, unavailable, or manually disabled.
		if !semtypes.IsSupplemental(p) || !p.Available() || m.providerDisabled(p.Name()) {
			continue
		}
		for _, l := range p.Languages() {
			if l != lang {
				continue
			}
			if err := m.checkProvider(ctx, p, repoRoot); err != nil {
				return nil, err
			}
			res, err := p.EnrichFile(ctx, g, repoRoot, filePath)
			if err != nil {
				m.logger.DebugContext(ctx, "supplemental incremental enrichment failed",
					slog.String("provider", p.Name()),
					slog.String("file", filePath),
					slog.Any("error", err),
				)
				break
			}
			if primary == nil {
				primary = res
				primaryErr = nil
			}
			break
		}
	}
	return primary, primaryErr
}

// hasLanguageInRepo checks whether the graph contains nodes belonging to repoRoot with a language
// matching the provider. Scans AllNodes, matching by language + FilePath prefix.
// Used to quickly skip irrelevant repositories before semantic enrichment, avoiding unnecessary
// SCIP/LSP subprocess spawning. Empty graph (zero nodes) is not filtered and left to the Provider
// to decide.
func (m *Manager) hasLanguageInRepo(ctx context.Context, g memstore.ContextStore, provider semtypes.Provider, repoRoot string) (bool, error) {
	providerLangs := provider.Languages()
	if len(providerLangs) == 0 {
		return false, nil
	}
	langSet := make(map[string]bool, len(providerLangs))
	for _, l := range providerLangs {
		langSet[strings.ToLower(l)] = true
	}
	normRoot := filepath.Clean(repoRoot) + string(filepath.Separator)
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return false, fmt.Errorf("read graph nodes: %w", err)
	}
	if len(nodes) == 0 {
		// An empty graph has no task language requiring a deep probe.
		return false, nil
	}
	for _, n := range nodes {
		if !langSet[strings.ToLower(n.Language)] {
			continue
		}
		abs := n.FilePath
		if !filepath.IsAbs(abs) {
			// Normalize via ToSlash then FromSlash to ensure cross-platform compatibility.
			abs = filepath.Join(repoRoot, filepath.FromSlash(filepath.Clean(abs)))
		}
		cleaned := filepath.Clean(abs)
		if strings.HasPrefix(cleaned, normRoot) {
			return true, nil
		}
		// Fallback: if FilePath is relative to repoRoot but contains ../ causing boundary escape,
		// try joining the cleaned FilePath directly under normRoot.
		if !filepath.IsAbs(n.FilePath) {
			relClean := filepath.Clean(filepath.FromSlash(n.FilePath))
			// Strip leading ../ components, keeping the pure relative part.
			for strings.HasPrefix(relClean, "..") || strings.HasPrefix(relClean, ".\\") || strings.HasPrefix(relClean, "../") {
				if idx := strings.IndexAny(relClean, "/\\"); idx >= 0 {
					relClean = relClean[idx+1:]
				} else {
					relClean = ""
					break
				}
			}
			if relClean != "" {
				abs2 := filepath.Join(repoRoot, relClean)
				if strings.HasPrefix(filepath.Clean(abs2), normRoot) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
