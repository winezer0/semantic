package scip

import (
	"context"
	"errors"
	"fmt"
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/processkit/processrunner"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/scipclient"
	"github.com/winezer0/semantic/scipstrategy"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/symbolmap"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	diagnosticSCIPSourceSnapshotUnavailable = "scip_source_snapshot_unavailable"
	diagnosticSCIPRangeEncodingUnknown      = "scip_range_encoding_unknown"
	scipSourceSnapshotUnavailableMessage    = "SCIP source snapshot unavailable for %q; occurrence columns remain unknown"
	scipRangeEncodingUnknownMessage         = "SCIP occurrence range encoding is unspecified or ambiguous for %q; occurrence columns remain unknown"
	convertSCIPOccurrenceRangeError         = "convert SCIP occurrence range in %s for %s: %w"
	invalidSCIPOccurrenceRangeError         = "invalid SCIP occurrence range in %s for %s"
)

// Enrich fully processes a repository: runs SCIP index generation, parses the index file, and writes semantic data to the graph store.
func (p *Provider) Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()
	indexFile, err := p.runIndexer(ctx, repoRoot)
	if err != nil {
		return nil, fmt.Errorf("scip indexer failed: %w", err)
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(indexFile)) }()
	index, err := scipclient.ParseSCIPFile(indexFile)
	if err != nil {
		return nil, fmt.Errorf("scip parse failed: %w", err)
	}
	result, err := p.enrichFromIndex(ctx, g, index, repoRoot)
	if err != nil {
		return nil, fmt.Errorf("enrich from SCIP index: %w", err)
	}
	result.Provider = p.Name()
	result.Language = p.languages[0]
	result.DurationMs = time.Since(start).Milliseconds()
	return result, nil
}

// EnrichFile performs single-file incremental semantic enrichment (SCIP currently does not support efficient incremental indexing).
func (p *Provider) EnrichFile(ctx context.Context, g memstore.ContextStore, repoRoot, filePath string) (*semtypes.EnrichResult, error) {
	return nil, nil
}

// runIndexer runs the SCIP index command, generates an index.scip temp file, and returns its full path.
func (p *Provider) runIndexer(parent context.Context, repoRoot string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "gortex-scip-*")
	if err != nil {
		return "", err
	}
	outputPath := filepath.Join(tmpDir, "index.scip")
	args := make([]string, len(p.args))
	copy(args, p.args)
	args = append(args, "--output", outputPath)
	ctx, cancel := context.WithTimeout(parent, p.timeout)
	defer cancel()
	result, err := processrunner.Run(ctx, processrunner.Invocation{
		Binary: p.command, Args: args, Directory: repoRoot, Environment: map[string]string{"SCIP_OUTPUT": outputPath},
	}, processrunner.RunOptions{})
	output := result.Output
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
	}
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s timed out after %s: %w\noutput: %s", p.command, p.timeout, errors.Join(ctx.Err(), err), string(output))
		}
		return "", fmt.Errorf("%s failed: %w\noutput: %s", p.command, err, string(output))
	}
	if _, err := os.Stat(outputPath); os.IsNotExist(err) {
		alternatives := []string{
			filepath.Join(repoRoot, "index.scip"),
			filepath.Join(repoRoot, "dump.scip"),
		}
		for _, alt := range alternatives {
			if _, err := os.Stat(alt); err == nil {
				data, err := os.ReadFile(alt)
				if err == nil {
					_ = os.WriteFile(outputPath, data, 0644)
					_ = os.Remove(alt)
					return outputPath, nil
				}
			}
		}
		_ = os.RemoveAll(tmpDir)
		return "", fmt.Errorf("scip output not found at %s", outputPath)
	}
	return outputPath, nil
}

// enrichFromIndex maps SCIP data to the Gortex graph.
// Four-stage pipeline: symbol mapping → reference edges → interface implementations → type metadata.
func (p *Provider) enrichFromIndex(ctx context.Context, g memstore.ContextStore, index *scipclient.SCIPIndex, repoRoot string) (*semtypes.EnrichResult, error) {
	result := &semtypes.EnrichResult{}
	symMap := symbolmap.NewSymbolMap()
	scipPathPrefix := computeSCIPPathPrefix(repoRoot)
	// Resolve strategy layer: select the appropriate strategy based on indexer name and language.
	// Provider.Name() returns a format like "scip-go", usable as the indexer name.
	indexerName := p.Name()
	lang := p.languages[0]
	st := scipstrategy.Resolve(indexerName, lang)
	// Phase 1: Iterate over all definition symbols (internal + external), build a [SCIP symbol → graph node ID] mapping table.
	for _, doc := range index.Documents {
		relPath := normalizeSCIPPath(doc.RelativePath, scipPathPrefix)
		if relPath == "" {
			continue
		}
		for _, occ := range doc.Occurrences {
			// Definitions are matched by line before source conversion, so validate every raw range before role-specific processing.
			if _, _, _, _, ok := occ.RangePositions(); !ok {
				return nil, fmt.Errorf(invalidSCIPOccurrenceRangeError, relPath, occ.Symbol)
			}
			if !occ.IsDefinition() {
				continue
			}
			line := occ.StartLine()
			expectedKinds := st.ExpectedDefinitionKinds(occ.Symbol)
			node, err := enrich.MatchNodeByFileLineAndKinds(ctx, g, relPath, line, expectedKinds)
			if err != nil {
				return nil, fmt.Errorf("match definition node: %w", err)
			}
			if node == nil {
				symName := st.ExtractSymbolName(occ.Symbol)
				if symName != "" {
					node, err = matchNodeByNameAndKinds(ctx, g, symName, relPath, expectedKinds)
					if err != nil {
						return nil, fmt.Errorf("match definition node by name: %w", err)
					}
				}
			}
			if node != nil {
				symMap.Add(occ.Symbol, node.ID)
				result.SymbolsCovered++
			}
		}
	}
	for _, ext := range index.ExternalSymbols {
		extResult, err := ensureExternalNodeWithStats(ctx, g, ext.Symbol, p.languages[0], p.Name())
		if err != nil {
			return nil, fmt.Errorf("materialize external symbol: %w", err)
		}
		if extResult.nodeID != "" {
			symMap.Add(ext.Symbol, extResult.nodeID)
			result.SymbolsCovered++
			if extResult.moduleEdgeAdded {
				result.EdgesAdded++
			}
		}
	}
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("read graph nodes: %w", err)
	}
	for _, n := range nodes {
		if n.Kind == basetypes.KindFile {
			continue
		}
		for _, lang := range p.languages {
			if n.Language == lang {
				result.SymbolsTotal++
				break
			}
		}
	}
	if result.SymbolsTotal > 0 {
		result.CoveragePercent = float64(result.SymbolsCovered) / float64(result.SymbolsTotal) * 100
	}
	if p.definitionsOnly {
		if p.logger != nil {
			p.logger.DebugContext(ctx, "scip: definitions-only fast path; skipping reference pass",
				slog.Int("symbols_covered", result.SymbolsCovered))
		}
		return result, nil
	}
	// Phase 2: Process all symbol references, create/confirm code reference relationship edges.
	for _, doc := range index.Documents {
		relPath := normalizeSCIPPath(doc.RelativePath, scipPathPrefix)
		if relPath == "" {
			continue
		}
		source, hasSource, sourceErr := scipDocumentSource(repoRoot, relPath, doc, index.Metadata)
		if sourceErr != nil {
			message := fmt.Sprintf(scipSourceSnapshotUnavailableMessage, relPath)
			if p.logger != nil {
				p.logger.WarnContext(ctx, message, slog.String("file", relPath), slog.Any("error", sourceErr))
			}
			recordSCIPDiagnostic(result, diagnosticSCIPSourceSnapshotUnavailable, message)
		}
		var coordinates *basetypes.SourceCoordinateMap
		if hasSource {
			coordinates = basetypes.NewSourceCoordinateMap(source)
		}
		warnedAmbiguousRange := false
		for _, occ := range doc.Occurrences {
			// Skip pure definition occurrences: those with only the Definition role and no Call/Reference/Implementation roles.
			// In SCIP, definitions and references can coexist in the same occurrence (e.g., a method call site is also a Definition),
			// so we must keep definition occurrences that also carry Call/Reference/Implementation roles.
			// For example, scip-go may mark an occurrence of fmt.Println as Definition+Declaration;
			// without the !occ.IsCall() check, such external calls would be incorrectly skipped.
			if occ.IsDefinition() && !occ.IsCall() && !occ.IsReference() && !occ.IsImplementation() {
				continue
			}
			refLine := occ.StartLine()
			var sourceCol *int
			if coordinates != nil {
				if start, _, err := scipOccurrencePublicRange(&occ, coordinates, doc.PositionEncoding); err != nil {
					if errors.Is(err, basetypes.ErrAmbiguousSourcePositionEncoding) {
						if !warnedAmbiguousRange {
							message := fmt.Sprintf(scipRangeEncodingUnknownMessage, relPath)
							if p.logger != nil {
								p.logger.WarnContext(ctx, message, slog.String("file", relPath), slog.String("symbol", occ.Symbol))
							}
							recordSCIPDiagnostic(result, diagnosticSCIPRangeEncodingUnknown, message)
							warnedAmbiguousRange = true
						}
					} else {
						return nil, fmt.Errorf(convertSCIPOccurrenceRangeError, relPath, occ.Symbol, err)
					}
				} else {
					refLine = start.Line
					column := start.Column
					sourceCol = &column
				}
			}
			refNode, err := findContainingNode(ctx, g, relPath, refLine)
			if err != nil {
				return nil, fmt.Errorf("find reference source node: %w", err)
			}
			if refNode == nil {
				continue
			}
			defNodeID, ok := symMap.GortexID(occ.Symbol)
			if !ok {
				// Symbol not in the mapping table; check if it looks like an external symbol (scip-go format).
				// External symbol format: scip-go gomod <module> <version> <package>/<symbol>(). or <package>/
				if strings.HasPrefix(occ.Symbol, "scip-go ") {
					// Call ensureExternalNodeWithStats to create/get an external node.
					extResult, err := ensureExternalNodeWithStats(ctx, g, occ.Symbol, p.languages[0], p.Name())
					if err != nil {
						return nil, fmt.Errorf("materialize occurrence external symbol: %w", err)
					}
					if extResult.nodeID != "" {
						symMap.Add(occ.Symbol, extResult.nodeID)
						defNodeID = extResult.nodeID
						ok = true
						if extResult.moduleEdgeAdded {
							result.EdgesAdded++
						}
					}
				}
				if !ok {
					continue
				}
			}
			if existing, err := claimSCIPEdge(ctx, g, refNode.ID, defNodeID, refLine, p.Name()); err != nil {
				return nil, fmt.Errorf("claim SCIP edge: %w", err)
			} else if existing != nil {
				result.EdgesConfirmed++
				continue
			}
			// Infer edge type via strategy layer based on SCIP SymbolRoles and symbol characteristics.
			targetNode, err := g.GetNodeContext(ctx, defNodeID)
			if err != nil {
				return nil, fmt.Errorf("read reference target node: %w", err)
			}
			targetKind := basetypes.KindFunction
			if targetNode != nil {
				targetKind = targetNode.Kind
			}
			kind := st.InferEdgeKind(occ.Symbol, occ.SymbolRoles, targetKind)
			if kind == "" {
				continue
			}
			// Avoid adding duplicate edges of the same type.
			existing, err := enrich.FindMatchingEdgeAt(ctx, g, enrich.EdgeLocationMatch{
				From: refNode.ID, To: defNodeID, Kind: kind,
				SourceFile: relPath, Line: refLine, SourceCol: sourceCol,
			})
			if err != nil {
				return nil, fmt.Errorf("find reference edge: %w", err)
			}
			if existing != nil {
				continue
			}
			if _, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
				From: refNode.ID, To: defNodeID, Kind: kind,
				SourceFile: relPath, Line: refLine, SourceCol: sourceCol,
				Provider: p.Name(), Origin: basetypes.OriginLSPResolved,
			}); err != nil {
				return nil, fmt.Errorf("persist reference edge: %w", err)
			}
			result.EdgesAdded++
		}
	}
	// Phase 3: Process SCIP interface implementation relationships, generate implements edges.
	// Iterate over relationships of both internal and external symbols.
	processRelationships := func(symbol string, rels []scipclient.SCIPRelationship) error {
		for _, rel := range rels {
			if !rel.IsImplementation {
				continue
			}
			implID, ok := symMap.GortexID(symbol)
			if !ok {
				continue
			}
			ifaceID, ok := symMap.GortexID(rel.Symbol)
			if !ok {
				continue
			}
			existing, err := enrich.FindMatchingEdge(ctx, g, implID, ifaceID, basetypes.EdgeImplements)
			if err != nil {
				return fmt.Errorf("find implementation edge: %w", err)
			}
			if existing != nil {
				if basetypes.OriginScore(existing.Origin) < basetypes.OriginScore(basetypes.OriginLSPResolved) {
					if err := enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name()); err != nil {
						return fmt.Errorf("confirm implementation edge: %w", err)
					}
					result.EdgesConfirmed++
				}
				continue
			}
			implNode, err := g.GetNodeContext(ctx, implID)
			if err != nil {
				return fmt.Errorf("read implementation node: %w", err)
			}
			if implNode == nil {
				continue
			}
			if _, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
				From: implID, To: ifaceID, Kind: basetypes.EdgeImplements,
				SourceFile: implNode.FilePath, Line: implNode.StartLine,
				Provider: p.Name(), Origin: basetypes.OriginLSPDispatch,
			}); err != nil {
				return fmt.Errorf("persist implementation edge: %w", err)
			}
			result.EdgesAdded++
		}
		return nil
	}
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			if err := processRelationships(sym.Symbol, sym.Relationships); err != nil {
				return nil, err
			}
		}
	}
	for _, ext := range index.ExternalSymbols {
		if err := processRelationships(ext.Symbol, ext.Relationships); err != nil {
			return nil, err
		}
	}
	if err := p.detectImplementsFallback(ctx, g, result); err != nil {
		return nil, fmt.Errorf("detect interface implementations: %w", err)
	}
	// Phase 4: Extract type information from SCIP symbol documentation, enrich node metadata.
	// Collect all modified nodes and batch-write them to storage at the end.
	var stampedNodes []*basetypes.Node
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			nodeID, ok := symMap.GortexID(sym.Symbol)
			if !ok {
				continue
			}
			node, err := g.GetNodeContext(ctx, nodeID)
			if err != nil {
				return nil, fmt.Errorf("read symbol node: %w", err)
			}
			if node == nil {
				continue
			}
			if len(sym.Documentation) > 0 {
				typeInfo := extractTypeFromDocs(sym.Documentation)
				if typeInfo != "" {
					enrich.EnrichNodeMeta(node, basetypes.MetaSemanticType, typeInfo, p.Name())
					result.NodesEnriched++
					stampedNodes = append(stampedNodes, node)
				}
			}
		}
	}
	if len(stampedNodes) > 0 {
		if err := g.AddBatchContext(ctx, stampedNodes, nil); err != nil {
			return nil, fmt.Errorf("persist SCIP metadata: %w", err)
		}
	}
	return result, nil
}

func recordSCIPDiagnostic(result *semtypes.EnrichResult, code, message string) {
	if result == nil {
		return
	}
	result.Diagnostics = append(result.Diagnostics, message)
	if result.DiagnosticCounts == nil {
		result.DiagnosticCounts = make(map[string]int)
	}
	result.DiagnosticCounts[code]++
}

// detectImplementsFallback supplements SCIP with implements edges by analyzing type node method signatures in the graph.
// SCIP indexes may not contain complete interface implementation relationships; this serves as a fallback mechanism.
func (p *Provider) detectImplementsFallback(ctx context.Context, g memstore.ContextStore, result *semtypes.EnrichResult) error {
	// Collect all interfaces and their method signatures.
	interfaceMethods := make(map[string][]string)
	nodes, err := g.AllNodesContext(ctx)
	if err != nil {
		return fmt.Errorf("read interface nodes: %w", err)
	}
	for _, n := range nodes {
		if n.Kind != basetypes.KindInterface {
			continue
		}
		methods := extractInterfaceMethods(n)
		if len(methods) > 0 {
			interfaceMethods[n.ID] = methods
		}
	}
	if len(interfaceMethods) == 0 {
		return nil
	}
	// Collect methods implemented by each type.
	typeMethods := make(map[string][]string)
	for _, n := range nodes {
		if n.Kind != basetypes.KindType {
			continue
		}
		methods, _ := n.Meta[basetypes.MetaMethods].([]any)
		for _, m := range methods {
			if ms, ok := m.(string); ok {
				typeMethods[n.ID] = append(typeMethods[n.ID], ms)
			}
		}
	}
	// Detect implementation relationships: type methods cover all interface methods.
	for ifaceID, ifaceMethods := range interfaceMethods {
		for typeID, tMethods := range typeMethods {
			if implementsAll(tMethods, ifaceMethods) {
				existing, err := enrich.FindMatchingEdge(ctx, g, typeID, ifaceID, basetypes.EdgeImplements)
				if err != nil {
					return fmt.Errorf("find fallback implementation edge: %w", err)
				}
				if existing == nil {
					node, err := g.GetNodeContext(ctx, typeID)
					if err != nil {
						return fmt.Errorf("read fallback type node: %w", err)
					}
					if node != nil {
						if _, err := enrich.AddSemanticEdge(ctx, g, enrich.SemanticEdgeSpec{
							From: typeID, To: ifaceID, Kind: basetypes.EdgeImplements,
							SourceFile: node.FilePath, Line: node.StartLine,
							Provider: p.Name(), Origin: basetypes.OriginLSPDispatch,
						}); err != nil {
							return fmt.Errorf("persist fallback implementation edge: %w", err)
						}
						result.EdgesAdded++
					}
				}
			}
		}
	}
	return nil
}

// extractInterfaceMethods extracts method signature list from an interface node's methods metadata.
func extractInterfaceMethods(n *basetypes.Node) []string {
	if n.Meta == nil {
		return nil
	}
	methods, _ := n.Meta[basetypes.MetaMethods].([]any)
	var result []string
	for _, m := range methods {
		if ms, ok := m.(string); ok {
			result = append(result, ms)
		}
	}
	return result
}

// implementsAll checks whether typeMethods contains all methods in interfaceMethods.
func implementsAll(typeMethods, ifaceMethods []string) bool {
	if len(typeMethods) < len(ifaceMethods) {
		return false
	}
	methodSet := make(map[string]bool, len(typeMethods))
	for _, m := range typeMethods {
		methodSet[m] = true
	}
	for _, m := range ifaceMethods {
		if !methodSet[m] {
			return false
		}
	}
	return true
}
