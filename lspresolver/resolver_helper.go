package lspresolver

import (
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/lspprovider"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ResolverHelper is an LSP definition query helper for the resolver.
type ResolverHelper struct {
	spawnOnce     sync.Once
	spawnErr      error
	poolSize      int
	pool          chan *lspprovider.Provider
	providers     []*lspprovider.Provider
	spawnFn       func() (*lspprovider.Provider, error)
	provider      *lspprovider.Provider
	workspaceRoot string
	extensions    map[string]struct{}
	timeout       time.Duration
	logger        *slog.Logger
}

// NewResolverHelper creates a resolver helper based on a single Provider.
func NewResolverHelper(provider *lspprovider.Provider, workspaceRoot string, timeout time.Duration, logger *slog.Logger) *ResolverHelper {
	if logger == nil {
		logger = logging.Nop()
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	if abs, err := filepath.Abs(workspaceRoot); err == nil {
		workspaceRoot = abs
	}
	exts := defaultExtensions(provider)
	helper := &ResolverHelper{provider: provider, poolSize: 1, workspaceRoot: workspaceRoot, extensions: exts, timeout: timeout, logger: logging.Normalize(logger)}
	helper.spawnOnce.Do(func() {
		helper.pool = make(chan *lspprovider.Provider, 1)
		if provider != nil {
			helper.providers = []*lspprovider.Provider{provider}
			helper.pool <- provider
		}
	})
	return helper
}

// NewLazyResolverHelper creates a resolver helper from a lazy factory.
func NewLazyResolverHelper(lookup func() (*lspprovider.Provider, error), workspaceRoot string, extensions []string, timeout time.Duration, logger *slog.Logger) *ResolverHelper {
	return NewPooledResolverHelper(lookup, workspaceRoot, extensions, timeout, 1, logger)
}

// NewPooledResolverHelper creates a resolver helper with a Provider pool.
func NewPooledResolverHelper(spawn func() (*lspprovider.Provider, error), workspaceRoot string, extensions []string, timeout time.Duration, poolSize int, logger *slog.Logger) *ResolverHelper {
	if logger == nil {
		logger = logging.Nop()
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	if poolSize <= 0 {
		poolSize = 4
	}
	if abs, err := filepath.Abs(workspaceRoot); err == nil {
		workspaceRoot = abs
	}
	exts := make(map[string]struct{})
	for _, ext := range extensions {
		exts[strings.ToLower(ext)] = struct{}{}
	}
	if len(exts) == 0 {
		exts = defaultExtensions(nil)
	}
	return &ResolverHelper{spawnFn: spawn, poolSize: poolSize, workspaceRoot: workspaceRoot, extensions: exts, timeout: timeout, logger: logging.Normalize(logger)}
}

// SupportsPath reports whether this helper handles the given path.
func (h *ResolverHelper) SupportsPath(relPath string) bool {
	if h == nil || relPath == "" {
		return false
	}
	if h.provider == nil && h.spawnFn == nil {
		return false
	}
	_, ok := h.extensions[strings.ToLower(filepath.Ext(relPath))]
	return ok
}

// Definition looks up the definition location of the specified identifier.
func (h *ResolverHelper) Definition(relPath string, oneBasedLine int, name string) (string, int, bool) {
	if h == nil || !h.SupportsPath(relPath) || oneBasedLine <= 0 || name == "" {
		return "", 0, false
	}
	if err := h.ensurePool(); err != nil || h.pool == nil {
		return "", 0, false
	}
	provider, release := h.borrow()
	defer release()
	if err := provider.EnsureClient(h.workspaceRoot); err != nil {
		return "", 0, false
	}
	if err := provider.EnsureFileOpen(h.workspaceRoot, relPath); err != nil {
		return "", 0, false
	}
	column := lspprovider.IdentifierColumn(provider.GetSource(h.workspaceRoot, relPath), oneBasedLine, name, 0)
	locations, err := provider.Definition(h.workspaceRoot, relPath, oneBasedLine-1, column)
	if err != nil || len(locations) == 0 {
		return "", 0, false
	}
	abs := lspprovider.URIToAbsLocalPath(locations[0].URI)
	if abs == "" {
		return "", 0, false
	}
	rel := abs
	if item, err := filepath.Rel(h.workspaceRoot, abs); err == nil {
		if strings.HasPrefix(item, "..") {
			return "", 0, false
		}
		rel = filepath.ToSlash(item)
	}
	return rel, basetypes.SourceLineFromZeroBased(locations[0].Range.Start.Line), true
}

// Close closes all Providers held by this helper.
func (h *ResolverHelper) Close() error {
	if h == nil {
		return nil
	}
	var firstErr error
	for _, provider := range h.providers {
		if provider == nil {
			continue
		}
		if err := provider.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ensurePool initializes the Provider pool.
func (h *ResolverHelper) ensurePool() error {
	h.spawnOnce.Do(func() {
		if h.spawnFn == nil {
			return
		}
		size := h.poolSize
		if size <= 0 {
			size = 1
		}
		pool := make(chan *lspprovider.Provider, size)
		providers := make([]*lspprovider.Provider, 0, size)
		for index := 0; index < size; index++ {
			provider, err := h.spawnFn()
			if err != nil {
				for _, item := range providers {
					_ = item.Close()
				}
				h.spawnErr = err
				return
			}
			providers = append(providers, provider)
			pool <- provider
		}
		if len(providers) > 0 {
			h.providers = providers
			h.pool = pool
		}
	})
	return h.spawnErr
}

// borrow borrows a Provider from the pool.
func (h *ResolverHelper) borrow() (*lspprovider.Provider, func()) {
	provider := <-h.pool
	return provider, func() { h.pool <- provider }
}

// defaultExtensions computes the default set of file extensions this helper handles.
func defaultExtensions(provider *lspprovider.Provider) map[string]struct{} {
	exts := make(map[string]struct{})
	if provider != nil {
		if spec := lspprovider.SpecByName(provider.Name()); spec != nil {
			for _, ext := range spec.Extensions {
				exts[strings.ToLower(ext)] = struct{}{}
			}
		}
	}
	if len(exts) == 0 {
		for _, ext := range []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"} {
			exts[ext] = struct{}{}
		}
	}
	return exts
}
