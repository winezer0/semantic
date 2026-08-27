package lspclient

import (
	"encoding/json"
	"strings"
)

type ReferenceParams struct {
	TextDocumentPositionParams
	Context ReferenceContext `json:"context"`
}

type ReferenceContext struct {
	IncludeDeclaration bool `json:"includeDeclaration"`
}
type ImplementationParams struct{ TextDocumentPositionParams }
type HoverParams struct{ TextDocumentPositionParams }

type HoverResult struct {
	Contents HoverContents `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
}

type HoverContents struct{ Value string }

// UnmarshalJSON handles multiple LSP hover response formats and extracts text content.
func (hc *HoverContents) UnmarshalJSON(data []byte) error {
	var mc MarkupContent
	if err := json.Unmarshal(data, &mc); err == nil && mc.Value != "" {
		hc.Value = mc.Value
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(data, &arr); err == nil {
		parts := make([]string, 0, len(arr))
		for _, raw := range arr {
			var s string
			if json.Unmarshal(raw, &s) == nil {
				parts = append(parts, s)
				continue
			}
			var ms MarkedString
			if json.Unmarshal(raw, &ms) == nil {
				parts = append(parts, ms.Value)
			}
		}
		hc.Value = strings.Join(parts, "\n")
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		hc.Value = s
		return nil
	}
	var ms MarkedString
	if err := json.Unmarshal(data, &ms); err == nil {
		hc.Value = ms.Value
	}
	return nil
}

type MarkedString struct {
	Language string `json:"language"`
	Value    string `json:"value"`
}

type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type CallHierarchyPrepareParams struct{ TextDocumentPositionParams }

type CallHierarchyItem struct {
	Name           string `json:"name"`
	Kind           int    `json:"kind"`
	URI            string `json:"uri"`
	Range          Range  `json:"range"`
	SelectionRange Range  `json:"selectionRange"`
}

type CallHierarchyIncomingCallsParams struct {
	Item CallHierarchyItem `json:"item"`
}
type CallHierarchyOutgoingCallsParams struct {
	Item CallHierarchyItem `json:"item"`
}

type CallHierarchyIncomingCall struct {
	From       CallHierarchyItem `json:"from"`
	FromRanges []Range           `json:"fromRanges"`
}

type CallHierarchyOutgoingCall struct {
	To         CallHierarchyItem `json:"to"`
	FromRanges []Range           `json:"fromRanges"`
}

type TypeHierarchyPrepareParams struct{ TextDocumentPositionParams }

type TypeHierarchyItem struct {
	Name           string `json:"name"`
	Kind           int    `json:"kind"`
	URI            string `json:"uri"`
	Range          Range  `json:"range"`
	SelectionRange Range  `json:"selectionRange"`
}

type TypeHierarchySupertypesParams struct {
	Item TypeHierarchyItem `json:"item"`
}
type TypeHierarchySubtypesParams struct {
	Item TypeHierarchyItem `json:"item"`
}

const (
	DiagSeverityError       = 1
	DiagSeverityWarning     = 2
	DiagSeverityInformation = 3
	DiagSeverityHint        = 4
)

type Diagnostic struct {
	Range              Range                          `json:"range"`
	Severity           int                            `json:"severity,omitempty"`
	Code               any                            `json:"code,omitempty"`
	CodeDescription    *DiagnosticCodeDescription     `json:"codeDescription,omitempty"`
	Source             string                         `json:"source,omitempty"`
	Message            string                         `json:"message"`
	Tags               []int                          `json:"tags,omitempty"`
	RelatedInformation []DiagnosticRelatedInformation `json:"relatedInformation,omitempty"`
	Data               any                            `json:"data,omitempty"`
}

type DiagnosticCodeDescription struct {
	Href string `json:"href"`
}

type DiagnosticRelatedInformation struct {
	Location Location `json:"location"`
	Message  string   `json:"message"`
}

type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     *int         `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

