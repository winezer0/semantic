package goanalysis

import (
	"go/ast"
	"go/types"
	"path/filepath"
)

// ImportBinding describes a compiler-resolved Go import declaration.
type ImportBinding struct {
	FilePath            string
	ImportPath          string
	LocalName           string
	DeclaredPackageName string
	StartLine           int
	StartCol            int
}

// ImportBindings returns bindings from the latest go/packages load for repoRoot.
func (p *Provider) ImportBindings(repoRoot string) []ImportBinding {
	absRoot := absolutePath(repoRoot)
	p.stateMu.RLock()
	stash := p.stashes[absRoot]
	p.stateMu.RUnlock()
	if stash == nil || stash.fset == nil {
		return nil
	}
	return collectImportBindings(stash)
}

func collectImportBindings(stash *goStash) []ImportBinding {
	bindings := make([]ImportBinding, 0)
	seen := make(map[string]struct{})
	for _, pkg := range stash.pkgs {
		if pkg == nil || pkg.TypesInfo == nil {
			continue
		}
		for _, file := range pkg.Syntax {
			bindings = appendUniqueImportBindings(bindings, seen, file, pkg.TypesInfo, stash)
		}
	}
	return bindings
}

func appendUniqueImportBindings(out []ImportBinding, seen map[string]struct{}, file *ast.File, info *types.Info, stash *goStash) []ImportBinding {
	if file == nil {
		return out
	}
	for _, spec := range file.Imports {
		binding, ok := importBindingFromSpec(spec, info, stash)
		if !ok {
			continue
		}
		key := binding.FilePath + ":" + binding.ImportPath + ":" + binding.LocalName
		if _, duplicate := seen[key]; !duplicate {
			seen[key] = struct{}{}
			out = append(out, binding)
		}
	}
	return out
}

func importBindingFromSpec(spec *ast.ImportSpec, info *types.Info, stash *goStash) (ImportBinding, bool) {
	if spec == nil || spec.Path == nil {
		return ImportBinding{}, false
	}
	pkgName, ok := info.Implicits[spec].(*types.PkgName)
	if !ok && spec.Name != nil {
		pkgName, ok = info.Defs[spec.Name].(*types.PkgName)
	}
	if !ok || pkgName.Imported() == nil {
		return ImportBinding{}, false
	}
	pos := stash.fset.Position(spec.Path.Pos())
	filePath := normalizeRelPath(relativePath(pos.Filename, stash.absRoot))
	if filePath == "" {
		return ImportBinding{}, false
	}
	local := pkgName.Name()
	return ImportBinding{FilePath: filePath, ImportPath: pkgName.Imported().Path(), LocalName: local, DeclaredPackageName: pkgName.Imported().Name(), StartLine: pos.Line, StartCol: pos.Column - 1}, true
}

func absolutePath(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return abs
}
