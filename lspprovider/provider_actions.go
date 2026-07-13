package lspprovider

import "github.com/winezer0/semantic/lspclient"

// CodeActions 查询指定范围内可用的代码操作。
func (p *Provider) CodeActions(repoRoot, relPath string, rng lspclient.Range, diagnostics []lspclient.Diagnostic, only []string) ([]lspclient.CodeActionOrCommand, error) {
	var actions []lspclient.CodeActionOrCommand
	err := p.WithDoc(repoRoot, relPath, func(doc *DocHandle) error {
		params := lspclient.CodeActionParams{TextDocument: lspclient.TextDocumentIdentifier{URI: doc.URI}, Range: rng, Context: lspclient.CodeActionContext{Diagnostics: diagnostics, Only: only}}
		return p.request(doc.RepoRoot, "textDocument/codeAction", params, &actions)
	})
	if err != nil {
		return nil, err
	}
	return actions, nil
}

// ApplyWorkspaceEdit 请求服务端或宿主应用应用工作区编辑。
func (p *Provider) ApplyWorkspaceEdit(repoRoot string, edit lspclient.WorkspaceEdit, label string) (*lspclient.ApplyWorkspaceEditResponse, error) {
	var result lspclient.ApplyWorkspaceEditResponse
	err := p.request(repoRoot, "workspace/applyEdit", lspclient.ApplyWorkspaceEditParams{Label: label, Edit: edit}, &result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// ExecuteCommand 执行服务端声明的工作区命令。
func (p *Provider) ExecuteCommand(repoRoot, command string, arguments []any) error {
	return p.request(repoRoot, "workspace/executeCommand", lspclient.ExecuteCommandParams{Command: command, Arguments: arguments}, nil)
}

// IncomingCalls 查询调用层级的入向调用。
func (p *Provider) IncomingCalls(repoRoot string, item lspclient.CallHierarchyItem) ([]lspclient.CallHierarchyIncomingCall, error) {
	var calls []lspclient.CallHierarchyIncomingCall
	if err := p.request(repoRoot, "callHierarchy/incomingCalls", lspclient.CallHierarchyIncomingCallsParams{Item: item}, &calls); err != nil {
		return nil, err
	}
	return calls, nil
}

// OutgoingCalls 查询调用层级的出向调用。
func (p *Provider) OutgoingCalls(repoRoot string, item lspclient.CallHierarchyItem) ([]lspclient.CallHierarchyOutgoingCall, error) {
	var calls []lspclient.CallHierarchyOutgoingCall
	if err := p.request(repoRoot, "callHierarchy/outgoingCalls", lspclient.CallHierarchyOutgoingCallsParams{Item: item}, &calls); err != nil {
		return nil, err
	}
	return calls, nil
}

// Supertypes 查询类型层级的父类型。
func (p *Provider) Supertypes(repoRoot string, item lspclient.TypeHierarchyItem) ([]lspclient.TypeHierarchyItem, error) {
	var items []lspclient.TypeHierarchyItem
	if err := p.request(repoRoot, "typeHierarchy/supertypes", lspclient.TypeHierarchySupertypesParams{Item: item}, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// Subtypes 查询类型层级的子类型。
func (p *Provider) Subtypes(repoRoot string, item lspclient.TypeHierarchyItem) ([]lspclient.TypeHierarchyItem, error) {
	var items []lspclient.TypeHierarchyItem
	if err := p.request(repoRoot, "typeHierarchy/subtypes", lspclient.TypeHierarchySubtypesParams{Item: item}, &items); err != nil {
		return nil, err
	}
	return items, nil
}
