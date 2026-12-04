package lspprovider

import (
	"path/filepath"

	"github.com/winezer0/parser/basetypes"
)

// DocHandle 表示 Provider 内建运行时持有的文档句柄。
type DocHandle struct {
	RepoRoot    string
	RelPath     string
	AbsPath     string
	URI         string
	source      []byte
	coordinates *basetypes.SourceCoordinateMap
}

// AcquireDoc 打开文档并增加运行时引用计数。
func (p *Provider) AcquireDoc(repoRoot, relPath string) (*DocHandle, error) {
	p.docLifecycleMu.Lock()
	defer p.docLifecycleMu.Unlock()
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	if err := p.EnsureClient(absRoot); err != nil {
		return nil, err
	}
	absPath := filepath.Join(absRoot, relPath)
	content, err := p.readSource(absRoot, relPath)
	if err != nil {
		return nil, err
	}
	p.docMu.Lock()
	if p.docRefs == nil {
		p.docRefs = map[string]int{}
	}
	p.docRefs[absPath]++
	p.docMu.Unlock()
	if err := p.openDocument(absRoot, relPath, content); err != nil {
		_ = p.releaseDocLocked(&DocHandle{RepoRoot: absRoot, RelPath: relPath, AbsPath: absPath, URI: pathToURI(absPath)})
		return nil, err
	}
	p.docMu.RLock()
	snapshot, ok := p.openSnapshots[absPath]
	p.docMu.RUnlock()
	if !ok {
		_ = p.releaseDocLocked(&DocHandle{RepoRoot: absRoot, RelPath: relPath, AbsPath: absPath, URI: pathToURI(absPath)})
		return nil, errDocumentSnapshotMismatch
	}
	snapshot = cloneSource(snapshot)
	return &DocHandle{RepoRoot: absRoot, RelPath: relPath, AbsPath: absPath, URI: pathToURI(absPath), source: snapshot, coordinates: basetypes.NewSourceCoordinateMap(snapshot)}, nil
}

// ReleaseDoc releases a document reference and closes the last active reference.
func (p *Provider) ReleaseDoc(handle *DocHandle) error {
	if handle == nil {
		return nil
	}
	p.docLifecycleMu.Lock()
	defer p.docLifecycleMu.Unlock()
	return p.releaseDocLocked(handle)
}

// releaseDocLocked updates references while docLifecycleMu is held.
func (p *Provider) releaseDocLocked(handle *DocHandle) error {
	p.docMu.Lock()
	count := p.docRefs[handle.AbsPath]
	if count > 1 {
		p.docRefs[handle.AbsPath] = count - 1
		p.docMu.Unlock()
		return nil
	}
	p.docMu.Unlock()
	if p.Client() != nil {
		if err := p.closeDocument(handle.RepoRoot, handle.RelPath); err != nil {
			return err
		}
	}
	p.docMu.Lock()
	delete(p.docRefs, handle.AbsPath)
	p.docMu.Unlock()
	return nil
}

// WithDoc 在安全文档作用域中执行一次业务逻辑。
func (p *Provider) WithDoc(repoRoot, relPath string, run func(*DocHandle) error) error {
	handle, err := p.AcquireDoc(repoRoot, relPath)
	if err != nil {
		return err
	}
	defer func() {
		_ = p.ReleaseDoc(handle)
	}()
	return run(handle)
}
