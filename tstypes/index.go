package tstypes

import (
	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/parser/modelutils/lexical"
)

// fileIndex binds file-local syntax facts to graph declarations.
type fileIndex struct {
	facts   *fileFacts
	imports map[string]string
	types   map[string]*basetypes.Node
	// superTypes also includes language-specific non-receiver declarations such as Ruby modules.
	superTypes map[string]*basetypes.Node
	funcs      []*basetypes.Node // Functions, methods, and closures with source ranges.
}

// enclosingCallable selects a unique innermost callable using exact half-open ranges.
func (idx *fileIndex) enclosingCallable(at basetypes.LexicalPosition) *basetypes.Node {
	var best *basetypes.Node
	for _, n := range idx.funcs {
		if !callableContains(n, at) {
			continue
		}
		if best == nil || callableWithin(n, best) {
			best = n
		}
	}
	if best == nil {
		return nil
	}
	// An owner must be nested within every containing range, even when spans overlap.
	for _, node := range idx.funcs {
		if node.ID != best.ID && callableContains(node, at) && !callableWithin(best, node) {
			return nil
		}
	}
	return best
}

// callableContains rejects unknown bounds before applying the shared half-open range contract.
func callableContains(node *basetypes.Node, at basetypes.LexicalPosition) bool {
	if node == nil || node.StartLine <= 0 || node.EndLine < node.StartLine || node.StartCol <= 0 || node.EndCol <= 0 {
		return false
	}
	return lexical.Contains(basetypes.LexicalScopeFact{
		Start: basetypes.LexicalPosition{Line: node.StartLine, Column: node.StartCol},
		End:   basetypes.LexicalPosition{Line: node.EndLine, Column: node.EndCol},
	}, at)
}

// callableWithin compares strict declaration range containment.
func callableWithin(inner, outer *basetypes.Node) bool {
	iStart := basetypes.LexicalPosition{Line: inner.StartLine, Column: inner.StartCol}
	iEnd := basetypes.LexicalPosition{Line: inner.EndLine, Column: inner.EndCol}
	oStart := basetypes.LexicalPosition{Line: outer.StartLine, Column: outer.StartCol}
	oEnd := basetypes.LexicalPosition{Line: outer.EndLine, Column: outer.EndCol}
	return !lexical.Before(iStart, oStart) && !lexical.Before(oEnd, iEnd) && (iStart != oStart || iEnd != oEnd)
}

// declaredCallable resolves line-only declaration facts only when unambiguous.
func (idx *fileIndex) declaredCallable(line int) *basetypes.Node {
	var found *basetypes.Node
	for _, node := range idx.funcs {
		if node.StartLine != line {
			continue
		}
		if found != nil {
			return nil
		}
		found = node
	}
	return found
}

// sameCallOccurrence never treats an unknown column as a wildcard for an exact call.
func sameCallOccurrence(edge *basetypes.Edge, call callFact, file string) bool {
	if edge == nil || edge.Kind != basetypes.EdgeCalls || call.column <= 0 ||
		edge.SourceFile != file || edge.Line != call.line || edge.SourceCol != call.column {
		return false
	}
	span, hasSpan := basetypes.CallSourceSpanFromMeta(edge.Meta)
	if hasSpan {
		return span == call.span
	}
	_, callHasSpan := basetypes.CallSourceSpanMetadata(call.span)
	return !callHasSpan
}
