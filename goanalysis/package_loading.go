package goanalysis

import (
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	moduleLoadStrategy         = "module"
	gopathLoadStrategy         = "gopath"
	go111ModuleEnvironment     = "GO111MODULE"
	goWorkEnvironment          = "GOWORK"
	goEnvironmentDisabledValue = "off"
)

type packageLoadResult struct {
	pkgs        []*packages.Package
	fset        *token.FileSet
	diagnostics []string
	strategy    string
}

// loadPackages loads all Go packages with type information in the given directory.
func (p *Provider) loadPackages(dir string) ([]*packages.Package, *token.FileSet, error) {
	loaded, err := p.loadPackagesWithDiagnostics(dir)
	if err != nil {
		return nil, nil, err
	}
	return loaded.pkgs, loaded.fset, nil
}

// loadPackagesWithDiagnostics loads packages using module mode or GOPATH mode and preserves package diagnostics.
func (p *Provider) loadPackagesWithDiagnostics(dir string) (packageLoadResult, error) {
	strategy := moduleLoadStrategy
	env := os.Environ()
	if !hasModuleContext(dir) {
		strategy = gopathLoadStrategy
		env = withEnvironmentValue(env, go111ModuleEnvironment, goEnvironmentDisabledValue)
		env = withEnvironmentValue(env, goWorkEnvironment, goEnvironmentDisabledValue)
	} else if fileExists(filepath.Join(dir, "go.mod")) {
		// A repository-local module must not accidentally inherit an unrelated parent workspace.
		// This matters when codeindex analyzes a fixture or checkout nested below the host project.
		env = withEnvironmentValue(env, goWorkEnvironment, goEnvironmentDisabledValue)
	}
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedImports |
			packages.NeedDeps |
			packages.NeedTypes |
			packages.NeedTypesInfo |
			packages.NeedSyntax |
			packages.NeedModule,
		Dir:   dir,
		Tests: p.includeTest,
		Fset:  token.NewFileSet(),
		Env:   env,
	}
	patterns, err := localPackagePatterns(dir)
	if err != nil {
		return packageLoadResult{strategy: strategy}, fmt.Errorf("discover local Go packages: %w", err)
	}
	pkgs, err := packages.Load(cfg, patterns...)
	loaded := packageLoadResult{fset: cfg.Fset, strategy: strategy}
	loaded.diagnostics = packageDiagnostics(pkgs, strategy)
	if err != nil {
		return loaded, fmt.Errorf("go package load using %s mode: %w", strategy, err)
	}
	for _, pkg := range pkgs {
		if pkg.TypesInfo != nil {
			loaded.pkgs = append(loaded.pkgs, pkg)
		}
	}
	if len(loaded.pkgs) == 0 {
		if len(loaded.diagnostics) == 0 {
			loaded.diagnostics = append(loaded.diagnostics, fmt.Sprintf("go package load using %s mode returned no typed packages", strategy))
		}
		return loaded, fmt.Errorf("no packages with type information using %s mode: %s", strategy, strings.Join(loaded.diagnostics, "; "))
	}
	return loaded, nil
}

// localPackagePatterns returns only directories containing Go source under root.
func localPackagePatterns(root string) ([]string, error) {
	directories := make(map[string]struct{})
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && isIgnoredPackageDirectory(entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".go") {
			directories[filepath.Dir(path)] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	patterns := make([]string, 0, len(directories))
	for directory := range directories {
		relative, err := filepath.Rel(root, directory)
		if err != nil {
			return nil, err
		}
		if relative == "." {
			patterns = append(patterns, ".")
			continue
		}
		patterns = append(patterns, "./"+filepath.ToSlash(relative))
	}
	if len(patterns) == 0 {
		return []string{"."}, nil
	}
	sort.Strings(patterns)
	return patterns, nil
}
func isIgnoredPackageDirectory(name string) bool {
	return name == "vendor" || name == "testdata" || strings.HasPrefix(name, ".")
}

// hasModuleContext reports whether the directory is inside a Go module.
func hasModuleContext(dir string) bool {
	current := filepath.Clean(dir)
	for {
		if fileExists(filepath.Join(current, "go.mod")) {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}

// fileExists reports whether path exists as a regular file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// withEnvironmentValue returns env with one key replaced by value.
func withEnvironmentValue(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, item := range env {
		if strings.HasPrefix(item, prefix) {
			continue
		}
		out = append(out, item)
	}
	return append(out, prefix+value)
}

// packageDiagnostics converts go/packages errors into stable user-facing diagnostics.
func packageDiagnostics(pkgs []*packages.Package, strategy string) []string {
	var diagnostics []string
	for _, pkg := range pkgs {
		for _, pkgErr := range pkg.Errors {
			location := pkgErr.Pos
			if location == "" {
				location = pkg.PkgPath
			}
			diagnostics = append(diagnostics, fmt.Sprintf("go package error using %s mode at %s: %s", strategy, location, pkgErr.Msg))
		}
	}
	return diagnostics
}
