package lspclient

const (
	CodeActionKindEmpty                 = ""
	CodeActionKindQuickFix              = "quickfix"
	CodeActionKindRefactor              = "refactor"
	CodeActionKindRefactorExtract       = "refactor.extract"
	CodeActionKindRefactorInline        = "refactor.inline"
	CodeActionKindRefactorRewrite       = "refactor.rewrite"
	CodeActionKindSource                = "source"
	CodeActionKindSourceOrganizeImports = "source.organizeImports"
	CodeActionKindSourceFixAll          = "source.fixAll"
)

type CodeActionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Context      CodeActionContext      `json:"context"`
}

type CodeActionContext struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	Only        []string     `json:"only,omitempty"`
	TriggerKind int          `json:"triggerKind,omitempty"`
}

type Command struct {
	Title     string `json:"title"`
	Command   string `json:"command"`
	Arguments []any  `json:"arguments,omitempty"`
}

type CodeAction struct {
	Title       string          `json:"title"`
	Kind        string          `json:"kind,omitempty"`
	Diagnostics []Diagnostic    `json:"diagnostics,omitempty"`
	IsPreferred bool            `json:"isPreferred,omitempty"`
	Disabled    *DisabledReason `json:"disabled,omitempty"`
	Edit        *WorkspaceEdit  `json:"edit,omitempty"`
	Command     *Command        `json:"command,omitempty"`
	Data        any             `json:"data,omitempty"`
}

type DisabledReason struct {
	Reason string `json:"reason"`
}

type CodeActionOrCommand struct {
	Title       string          `json:"title,omitempty"`
	Command     string          `json:"command,omitempty"`
	Arguments   []any           `json:"arguments,omitempty"`
	Kind        string          `json:"kind,omitempty"`
	Edit        *WorkspaceEdit  `json:"edit,omitempty"`
	Diagnostics []Diagnostic    `json:"diagnostics,omitempty"`
	IsPreferred bool            `json:"isPreferred,omitempty"`
	Disabled    *DisabledReason `json:"disabled,omitempty"`
	Data        any             `json:"data,omitempty"`
}

// IsCommand checks whether this union type is the legacy Command form.
func (a *CodeActionOrCommand) IsCommand() bool {
	return a != nil && a.Command != "" && a.Edit == nil
}

// AsCodeAction projects the union type into a unified CodeAction structure.
func (a *CodeActionOrCommand) AsCodeAction() *CodeAction {
	if a == nil {
		return nil
	}
	out := &CodeAction{
		Title:       a.Title,
		Kind:        a.Kind,
		Edit:        a.Edit,
		Diagnostics: a.Diagnostics,
		IsPreferred: a.IsPreferred,
		Disabled:    a.Disabled,
		Data:        a.Data,
	}
	if a.Command != "" {
		out.Command = &Command{Title: a.Title, Command: a.Command, Arguments: a.Arguments}
	}
	return out
}

type WorkspaceEdit struct {
	Changes         map[string][]TextEdit `json:"changes,omitempty"`
	DocumentChanges []TextDocumentEdit    `json:"documentChanges,omitempty"`
}

type TextDocumentEdit struct {
	TextDocument VersionedTextDocumentIdentifier `json:"textDocument"`
	Edits        []TextEdit                      `json:"edits"`
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type ApplyWorkspaceEditParams struct {
	Label string        `json:"label,omitempty"`
	Edit  WorkspaceEdit `json:"edit"`
}

type ApplyWorkspaceEditResponse struct {
	Applied       bool   `json:"applied"`
	FailureReason string `json:"failureReason,omitempty"`
}

type ExecuteCommandParams struct {
	Command   string `json:"command"`
	Arguments []any  `json:"arguments,omitempty"`
}

