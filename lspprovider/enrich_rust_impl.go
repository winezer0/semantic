package lspprovider

import (
	"context"
	"fmt"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

const (
	errReadRustImplementationCandidates = "read Rust implementation candidates: %w"
	errReadRustImplementationType       = "read Rust implementation type: %w"
	errConfirmRustImplementation        = "confirm Rust implementation occurrence: %w"
	rustImplementationNotUnique         = "Rust implementation occurrence is not unique"
)

type rustImplementationMatch struct {
	root     string
	trait    *basetypes.Node
	location lspclient.Location
}

// confirmRustImplementation uses the AST occurrence because Rust locations identify impl blocks.
func (p *Provider) confirmRustImplementation(ctx context.Context, g memstore.ContextStore, match rustImplementationMatch, result *semtypes.EnrichResult) error {
	root, trait, location := match.root, match.trait, match.location
	edges, err := g.AllEdgesContext(ctx)
	if err != nil {
		return fmt.Errorf(errReadRustImplementationCandidates, err)
	}
	path := uriToPath(location.URI, root)
	start := basetypes.SourceLineFromZeroBased(location.Range.Start.Line)
	end := basetypes.SourceLineFromZeroBased(location.Range.End.Line)
	var candidates []*basetypes.Edge
	for _, edge := range edges {
		if edge == nil || edge.Kind != basetypes.EdgeImplements || path == "" || edge.SourceFile != path || edge.Line < start || edge.Line > end {
			continue
		}
		if target, unresolved := edge.UnresolvedTargetInfo(); edge.To != trait.ID && (!unresolved || target.Name != trait.Name) {
			continue
		}
		source, err := g.GetNodeContext(ctx, edge.From)
		if err != nil {
			return fmt.Errorf(errReadRustImplementationType, err)
		}
		if source != nil && source.Kind == basetypes.KindType && source.Language == basetypes.LanguageRust && !basetypes.IsUnresolvedTarget(source.ID) {
			candidates = append(candidates, edge)
		}
	}
	if len(candidates) != 1 {
		if p.logger != nil {
			p.logger.DebugContext(ctx, rustImplementationNotUnique, "file", path, "line", start, "trait", trait.ID, "candidates", len(candidates))
		}
		return nil
	}
	edge := candidates[0]
	if edge.To == trait.ID && basetypes.OriginScore(edge.Origin) >= basetypes.OriginScore(basetypes.OriginLSPResolved) {
		return nil
	}
	if _, err := enrich.ReplaceAndConfirmEdge(ctx, g, edge, trait.ID, p.Name(), basetypes.OriginLSPResolved); err != nil {
		return fmt.Errorf(errConfirmRustImplementation, err)
	}
	result.EdgesConfirmed++
	return nil
}
