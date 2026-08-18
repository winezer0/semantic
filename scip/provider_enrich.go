package scip

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/memstore"
	"github.com/winezer0/semantic/enrich"
	"github.com/winezer0/semantic/scipclient"
	"github.com/winezer0/semantic/scipstrategy"
	"github.com/winezer0/semantic/semtypes"
	"github.com/winezer0/semantic/symbolmap"
	"go.uber.org/zap"
)

// Enrich fully processes a repository: runs SCIP index generation, parses the index file, and writes semantic data to the graph store.
func (p *Provider) Enrich(ctx context.Context, g memstore.ContextStore, repoRoot string) (*semtypes.EnrichResult, error) {
	start := time.Now()

	indexFile, err := p.runIndexer(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("scip indexer failed: %w", err)
	}
	defer func() { _ = os.Remove(indexFile) }()

	index, err := scipclient.ParseSCIPFile(indexFile)
	if err != nil {
		return nil, fmt.Errorf("scip parse failed: %w", err)
	}

	result := p.enrichFromIndex(ctx, g, index, repoRoot)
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
func (p *Provider) runIndexer(repoRoot string) (string, error) {
	tmpDir, err := os.MkdirTemp("", "gortex-scip-*")
	if err != nil {
		return "", err
	}

	outputPath := filepath.Join(tmpDir, "index.scip")

	args := make([]string, len(p.args))
	copy(args, p.args)
	args = append(args, "--output", outputPath)

	ctx, cancel := context.WithTimeout(context.Background(), p.timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, p.command, args...)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "SCIP_OUTPUT="+outputPath)

	output, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s timed out after %s: %w\noutput: %s", p.command, p.timeout, ctx.Err(), string(output))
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
func (p *Provider) enrichFromIndex(ctx context.Context, g memstore.ContextStore, index *scipclient.SCIPIndex, repoRoot string) *semtypes.EnrichResult {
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
			if !occ.IsDefinition() {
				continue
			}
			line := occ.StartLine()
			expectedKinds := st.ExpectedDefinitionKinds(occ.Symbol)
			node := enrich.MatchNodeByFileLineAndKinds(g, relPath, line, expectedKinds)
			if node == nil {
				symName := st.ExtractSymbolName(occ.Symbol)
				if symName != "" {
					node = matchNodeByNameAndKinds(ctx, g, symName, relPath, expectedKinds)
				}
			}
			if node != nil {
				symMap.Add(occ.Symbol, node.ID)
				result.SymbolsCovered++
			}
		}
	}
	for _, ext := range index.ExternalSymbols {
		extResult := ensureExternalNodeWithStats(ctx, g, ext.Symbol, p.languages[0], p.Name())
		if extResult.nodeID != "" {
			symMap.Add(ext.Symbol, extResult.nodeID)
			result.SymbolsCovered++
			if extResult.moduleEdgeAdded {
				result.EdgesAdded++
			}
		}
	}

	for _, n := range memstore.MustReadAllNodes(context.Background(), g) {
		if n.Kind == basetypes.KindFile || n.Kind == basetypes.KindImport {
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
			p.logger.Debug("scip: definitions-only fast path; skipping reference pass",
				zap.Int("symbols_covered", result.SymbolsCovered))
		}
		return result
	}

	// Phase 2: Process all symbol references, create/confirm code reference relationship edges.
	for _, doc := range index.Documents {
		relPath := normalizeSCIPPath(doc.RelativePath, scipPathPrefix)
		if relPath == "" {
			continue
		}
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
			refNode := findContainingNode(ctx, g, relPath, refLine)
			if refNode == nil {
				continue
			}
			defNodeID, ok := symMap.GortexID(occ.Symbol)
			if !ok {
				// Symbol not in the mapping table; check if it looks like an external symbol (scip-go format).
				// External symbol format: scip-go gomod <module> <version> <package>/<symbol>(). or <package>/
				if strings.HasPrefix(occ.Symbol, "scip-go ") {
					// Call ensureExternalNodeWithStats to create/get an external node.
					extResult := ensureExternalNodeWithStats(ctx, g, occ.Symbol, p.languages[0], p.Name())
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
			if existing := claimSCIPEdge(ctx, g, refNode.ID, defNodeID, refLine, p.Name()); existing != nil {
				result.EdgesConfirmed++
				continue
			}
			// Infer edge type via strategy layer based on SCIP SymbolRoles and symbol characteristics.
			targetNode := memstore.MustReadNode(context.Background(), g, defNodeID)
			targetKind := basetypes.KindFunction
			if targetNode != nil {
				targetKind = targetNode.Kind
			}
			kind := st.InferEdgeKind(occ.Symbol, occ.SymbolRoles, targetKind)
			if kind == "" {
				continue
			}
			// Avoid adding duplicate edges of the same type.
			if enrich.FindMatchingEdge(g, refNode.ID, defNodeID, kind) != nil {
				continue
			}
			enrich.AddSemanticEdge(ctx, g, refNode.ID, defNodeID, kind, relPath, refLine, p.Name(), basetypes.OriginLSPResolved)
			result.EdgesAdded++
		}
	}

	// Phase 3: Process SCIP interface implementation relationships, generate implements edges.
	// Iterate over relationships of both internal and external symbols.
	processRelationships := func(symbol string, rels []scipclient.SCIPRelationship) {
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
			existing := enrich.FindMatchingEdge(g, implID, ifaceID, basetypes.EdgeImplements)
			if existing != nil {
				if existing.Confidence < 1.0 {
					enrich.ConfirmEdgeInStore(ctx, g, existing, p.Name())
					result.EdgesConfirmed++
				}
				continue
			}
			implNode := memstore.MustReadNode(context.Background(), g, implID)
			if implNode == nil {
				continue
			}
			enrich.AddSemanticEdge(ctx, g, implID, ifaceID, basetypes.EdgeImplements,
				implNode.FilePath, implNode.StartLine, p.Name(), basetypes.OriginLSPDispatch)
			result.EdgesAdded++
		}
	}
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			processRelationships(sym.Symbol, sym.Relationships)
		}
	}
	for _, ext := range index.ExternalSymbols {
		processRelationships(ext.Symbol, ext.Relationships)
	}

	p.detectImplementsFallback(ctx, g, result)

	// Phase 4: Extract type information from SCIP symbol documentation, enrich node metadata.
	// Collect all modified nodes and batch-write them to storage at the end.
	var stampedNodes []*basetypes.Node
	for _, doc := range index.Documents {
		for _, sym := range doc.Symbols {
			nodeID, ok := symMap.GortexID(sym.Symbol)
			if !ok {
				continue
			}
			node := memstore.MustReadNode(context.Background(), g, nodeID)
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
		g.AddBatchContext(ctx, stampedNodes, nil)
	}

	return result
}

// detectImplementsFallback supplements SCIP with implements edges by analyzing type node method signatures in the graph.
// SCIP indexes may not contain complete interface implementation relationships; this serves as a fallback mechanism.
func (p *Provider) detectImplementsFallback(ctx context.Context, g memstore.ContextStore, result *semtypes.EnrichResult) {
	// Collect all interfaces and their method signatures.
	interfaceMethods := make(map[string][]string)
	for _, n := range memstore.MustReadAllNodes(context.Background(), g) {
		if n.Kind != basetypes.KindInterface {
			continue
		}
		methods := extractInterfaceMethods(n)
		if len(methods) > 0 {
			interfaceMethods[n.ID] = methods
		}
	}
	if len(interfaceMethods) == 0 {
		return
	}

	// Collect methods implemented by each type.
	typeMethods := make(map[string][]string)
	for _, n := range memstore.MustReadAllNodes(context.Background(), g) {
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
				if existing := enrich.FindMatchingEdge(g, typeID, ifaceID, basetypes.EdgeImplements); existing == nil {
					node := memstore.MustReadNode(context.Background(), g, typeID)
					if node != nil {
						enrich.AddSemanticEdge(ctx, g, typeID, ifaceID, basetypes.EdgeImplements, node.FilePath, node.StartLine, p.Name(), basetypes.OriginLSPDispatch)
						result.EdgesAdded++
					}
				}
			}
		}
	}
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
