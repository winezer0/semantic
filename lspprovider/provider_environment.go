package lspprovider

import (
	"strings"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/internal/goenv"
)

// processEnvironment isolates Go tools while preserving explicit provider overrides.
func (p *Provider) processEnvironment(root string) []string {
	if !p.languageMatches(basetypes.LanguageGo) {
		return p.env
	}
	for _, entry := range p.env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, goenv.WorkspaceKey) {
			return p.env
		}
	}
	return goenv.ForRoot(root, p.env)
}
