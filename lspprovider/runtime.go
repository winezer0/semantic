package lspprovider

import "path/filepath"

// DocHandle 表示 Provider 内建运行时持有的文档句柄。
type DocHandle struct {
	RepoRoot string
	RelPath  string
	AbsPath  string
	URI      string
}

// AcquireDoc 打开文档并增加运行时引用计数。
func (p *Provider) AcquireDoc(repoRoot, relPath string) (*DocHandle, error) {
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
		p.ReleaseDoc(&DocHandle{RepoRoot: absRoot, RelPath: relPath, AbsPath: absPath, URI: pathToURI(absPath)})
		return nil, err
	}
	return &DocHandle{RepoRoot: absRoot, RelPath: relPath, AbsPath: absPath, URI: pathToURI(absPath)}, nil
}

// ReleaseDoc releases a document reference and closes the last active reference.
func (p *Provider) ReleaseDoc(handle *DocHandle) error {
	if handle == nil {
		return nil
	}
	p.docMu.Lock()
	count := p.docRefs[handle.AbsPath]
	if count > 1 {
		p.docRefs[handle.AbsPath] = count - 1
		p.docMu.Unlock()
		return nil
	}
	delete(p.docRefs, handle.AbsPath)
	p.docMu.Unlock()
	if p.Client() == nil {
		return nil
	}
	return p.closeDocument(handle.RepoRoot, handle.RelPath)
}

// WithDoc 在安全文档作用域中执行一次业务逻辑。
func (p *Provider) WithDoc(repoRoot, relPath string, run func(*DocHandle) error) error {
	handle, err := p.AcquireDoc(repoRoot, relPath)
	if err != nil {
		return err
	}
	absPath := handle.AbsPath
	p.reconnectMu.Lock()
	p.reconnectDocPath = absPath
	p.reconnectMu.Unlock()
	defer func() {
		p.reconnectMu.Lock()
		p.reconnectDocPath = ""
		p.reconnectMu.Unlock()
		_ = p.ReleaseDoc(handle)
	}()
	return run(handle)
}
