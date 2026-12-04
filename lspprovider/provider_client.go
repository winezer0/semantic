package lspprovider

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// ensureClient serializes connection creation with terminal provider shutdown.
// Tests may replace connectOnce to inject a connection factory.
func (p *Provider) ensureClient(workspaceRoot string) error {
	p.reconnectMu.Lock()
	defer p.reconnectMu.Unlock()
	return p.ensureClientLocked(workspaceRoot)
}

// ensureClientLocked requires reconnectMu and rejects a closed provider.
// It does not acquire reconnectMu recursively.
func (p *Provider) ensureClientLocked(workspaceRoot string) error {
	if p.closing.Load() {
		return errProviderClosed
	}
	if p.Client() != nil {
		select {
		case <-p.Client().Done():
			if err := p.resetForReconnect(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	if p.Client() == nil {
		p.capsMu.Lock()
		p.caps = lspclient.ServerCapabilities{}
		p.positionEncoding = basetypes.SourcePositionEncodingUTF16
		p.dynamicCaps = map[string]lspclient.Registration{}
		p.capsMu.Unlock()
		if p.connectOnce != nil {
			err := p.connectOnce(workspaceRoot)
			if err == nil && p.Client() != nil {
				return p.reopenCachedDocuments(p.Client())
			}
			return err
		}
		err := p.dialOrSpawnAndInit(workspaceRoot)
		if err == nil && p.Client() != nil {
			return p.reopenCachedDocuments(p.Client())
		}
		return err
	}
	return nil
}

// dialOrSpawnAndInit creates a connection, initializes LSP and joins failure cleanup.
func (p *Provider) dialOrSpawnAndInit(workspaceRoot string) error {
	if err := p.runPreflights(workspaceRoot); err != nil {
		return err
	}
	client, err := p.dialOrSpawn(workspaceRoot)
	if err != nil {
		return err
	}
	p.setPendingClient(client)
	defer p.setPendingClient(nil)
	if p.closing.Load() {
		cleanupErr := client.Shutdown()
		if cleanupErr != nil {
			p.setClient(client)
		}
		return errors.Join(errProviderClosed, cleanupErr)
	}
	p.installClientHooks(client)
	if err := p.initializeClient(client, workspaceRoot); err != nil {
		cleanupErr := client.Shutdown()
		if cleanupErr != nil {
			p.setClient(client)
		}
		return errors.Join(err, cleanupErr)
	}
	if p.closing.Load() {
		cleanupErr := client.Shutdown()
		if cleanupErr != nil {
			p.setClient(client)
		}
		return errors.Join(errProviderClosed, cleanupErr)
	}
	p.setClient(client)
	return nil
}

// dialOrSpawn attaches to a configured server or starts a local subprocess.
func (p *Provider) dialOrSpawn(workspaceRoot string) (*lspclient.Client, error) {
	if p.connect != nil {
		if err := p.connect.Validate(); err != nil {
			return nil, fmt.Errorf("lsp passive attach: %w", err)
		}
		client, err := lspclient.NewClientWithTransport(&lspclient.DialTransport{Network: p.connect.Network, Address: p.connect.Address}, p.logger)
		if err == nil {
			p.dialBackoff = dialBackoffStart
			return client, nil
		}
		if !p.connect.FallbackSpawn {
			return nil, err
		}
	}
	if p.command == "" {
		return nil, fmt.Errorf("lsp: no command configured")
	}
	return lspclient.NewClient(p.command, p.args, p.processEnvironment(workspaceRoot), workspaceRoot, p.logger)
}

// installClientHooks 注册诊断与动态能力所需的回调。
func (p *Provider) installClientHooks(client *lspclient.Client) {
	client.OnNotification("textDocument/publishDiagnostics", func(_ string, params json.RawMessage) {
		var payload lspclient.PublishDiagnosticsParams
		if err := json.Unmarshal(params, &payload); err != nil {
			return
		}
		abs := uriToAbsLocalPath(payload.URI)
		if abs == "" {
			return
		}
		p.docMu.Lock()
		p.lastDiag[abs] = payload.Diagnostics
		p.docMu.Unlock()
		p.fanoutDiagnostics(abs, payload.Diagnostics)
	})
	for _, method := range []string{"$/progress", "window/logMessage", "window/showMessage", "telemetry/event", "$/cancelRequest"} {
		client.OnNotification(method, func(_ string, _ json.RawMessage) {})
	}
	client.OnRequest("workspace/configuration", func(_ string, _ json.RawMessage) (any, *lspclient.JSONRPCError) {
		return []any{nil}, nil
	})
	client.OnRequest("client/registerCapability", func(_ string, params json.RawMessage) (any, *lspclient.JSONRPCError) {
		p.applyRegistrations(params)
		return nil, nil
	})
	client.OnRequest("client/unregisterCapability", func(_ string, params json.RawMessage) (any, *lspclient.JSONRPCError) {
		p.applyUnregistrations(params)
		return nil, nil
	})
	client.OnNotification("client/registerCapability", func(_ string, params json.RawMessage) { p.applyRegistrations(params) })
	client.OnNotification("client/unregisterCapability", func(_ string, params json.RawMessage) { p.applyUnregistrations(params) })
	// 1. 处理服务端创建进度条的请求
	client.OnRequest("window/workDoneProgress/create", func(_ string, params json.RawMessage) (any, *lspclient.JSONRPCError) {
		p.logger.Debug("received window/workDoneProgress/create", slog.String("params", string(params)))
		// 必须返回 null 表示同意创建
		return nil, nil
	})
	// 2. 处理进度通知
	client.OnNotification("$/progress", func(_ string, params json.RawMessage) {
		p.logger.Debug("received $/progress", slog.String("params", string(params)))
		var payload struct {
			Token string `json:"token"`
			Value struct {
				Kind string `json:"kind"` // "begin", "report", "end"
			} `json:"value"`
		}
		if err := json.Unmarshal(params, &payload); err == nil {
			p.progressMu.Lock()
			defer p.progressMu.Unlock()
			if payload.Value.Kind == "begin" {
				p.activeProgress[payload.Token] = true
			} else if payload.Value.Kind == "end" {
				delete(p.activeProgress, payload.Token)
				// 如果所有后台任务都完成了，唤醒等待的协程
				if len(p.activeProgress) == 0 {
					p.readyCond.Broadcast()
				}
			}
		}
	})
}

// initializeClient completes the LSP initialize and initialized handshake.
func (p *Provider) initializeClient(client *lspclient.Client, workspaceRoot string) error {
	params := lspclient.InitializeParams{
		ProcessID:        os.Getpid(),
		RootURI:          pathToURI(workspaceRoot),
		WorkspaceFolders: buildWorkspaceFolders(workspaceRoot, p.workspaceFolders),
		Capabilities: lspclient.ClientCapabilities{
			General:      &lspclient.GeneralClientCapabilities{PositionEncodings: []string{lspPositionEncodingUTF8, lspPositionEncodingUTF16, lspPositionEncodingUTF32}},
			Workspace:    &lspclient.WorkspaceClientCapabilities{ApplyEdit: true, WorkspaceFolders: true, Configuration: true, ExecuteCommand: &lspclient.ExecuteCommandCapability{DynamicRegistration: true}, WorkspaceEdit: &lspclient.WorkspaceEditClientCapabilities{DocumentChanges: true, ResourceOperations: []string{"create", "rename", "delete"}}},
			TextDocument: lspclient.TextDocumentClientCapabilities{Synchronization: &lspclient.SynchronizationCapability{DynamicRegistration: true}, Implementation: &lspclient.ImplementationCapability{DynamicRegistration: true}, References: &lspclient.ReferencesCapability{DynamicRegistration: true}, Definition: &lspclient.DefinitionCapability{DynamicRegistration: true}, Hover: &lspclient.HoverCapability{ContentFormat: []string{"plaintext"}}, CallHierarchy: &lspclient.CallHierarchyCapability{DynamicRegistration: true}, TypeHierarchy: &lspclient.TypeHierarchyCapability{DynamicRegistration: true}, PublishDiagnostics: &lspclient.PublishDiagnosticsCapability{RelatedInformation: true, VersionSupport: true}},
			Window: &lspclient.WindowClientCapabilities{
				WorkDoneProgress: true,
			},
		},
	}
	if opts := effectiveInitializationOptions(p.spec); len(opts) > 0 {
		params.InitializationOptions = opts
	}
	var result lspclient.InitializeResult
	if err := client.Call(lspclient.MethodInitialize, params, &result); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	positionEncoding, err := parseLSPPositionEncoding(result.Capabilities.PositionEncoding)
	if err != nil {
		return fmt.Errorf(initializeLSPPositionEncodingError, err)
	}
	p.capsMu.Lock()
	p.caps = result.Capabilities
	p.positionEncoding = positionEncoding
	p.capsMu.Unlock()
	if err := client.Notify(lspclient.MethodInitialized, struct{}{}); err != nil {
		return fmt.Errorf("initialized: %w", err)
	}
	// 1. 强制延迟 (兜底机制)
	if p.initDelay > 0 {
		p.logger.Debug("waiting for init delay", slog.Duration("delay", p.initDelay))
		timer := time.NewTimer(p.initDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-p.lifecycleContext().Done():
			return errProviderClosed
		}
	}
	// 2. 智能等待 (基于进度通知)
	if err := p.WaitUntilReady(); err != nil {
		p.logger.Warn("lsp server might not be fully ready", slog.Any("error", err))
	}
	return nil
}

// errProviderClosed prevents a closed provider from publishing a late client.
var errProviderClosed = errors.New(providerClosedMessage)

const providerClosedMessage = "LSP provider is closed"

// WaitUntilReady bounds progress observation without leaving condition waiters behind.
func (p *Provider) WaitUntilReady() error {
	if p.closing.Load() {
		return errProviderClosed
	}
	if p.initTimeout <= 0 {
		return nil
	}
	initial := time.NewTimer(3 * time.Second)
	defer initial.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		if p.closing.Load() {
			return errProviderClosed
		}
		p.progressMu.RLock()
		active := len(p.activeProgress) > 0
		p.progressMu.RUnlock()
		if active {
			break
		}
		select {
		case <-initial.C:
			return nil
		case <-tick.C:
		}
	}
	p.progressMu.Lock()
	expired := false
	timer := time.AfterFunc(p.initTimeout, func() {
		p.progressMu.Lock()
		expired = true
		p.readyCond.Broadcast()
		p.progressMu.Unlock()
	})
	defer timer.Stop()
	defer p.progressMu.Unlock()
	for len(p.activeProgress) > 0 && !expired && !p.closing.Load() {
		p.readyCond.Wait()
	}
	if p.closing.Load() {
		return errProviderClosed
	}
	if expired {
		return fmt.Errorf("timeout after %v", p.initTimeout)
	}
	return nil
}

// effectiveInitializationOptions 返回当前服务最终使用的初始化参数。
func effectiveInitializationOptions(spec *semtypes.LSPProviderConfig) json.RawMessage {
	if spec == nil {
		return nil
	}
	return spec.InitializationOptions
}

// resetForReconnect retains ownership when reclaiming a failed client fails.
// Document references remain available for reopening after a successful reset.
func (p *Provider) resetForReconnect() error {
	if p.Client() != nil {
		if err := p.Client().Abort(); err != nil {
			return err
		}
		p.setClient(nil)
	}
	p.docMu.Lock()
	p.docVersions = map[string]int{}
	p.openDocs = map[string]bool{}
	p.lastDiag = map[string][]lspclient.Diagnostic{}
	// docRefs 保留，不清空——重连后 reopenCachedDocuments 需要它判断哪些文档应恢复
	p.docMu.Unlock()
	return nil
}

// fanoutDiagnostics 将诊断广播给等待者与钩子。
func (p *Provider) fanoutDiagnostics(absPath string, diags []lspclient.Diagnostic) {
	p.diagWaitersMu.Lock()
	waiters := p.diagWaiters[absPath]
	delete(p.diagWaiters, absPath)
	p.diagWaitersMu.Unlock()
	for _, waiter := range waiters {
		select {
		case waiter <- diags:
		default:
		}
	}
	p.diagHookMu.RLock()
	hook := p.diagHook
	p.diagHookMu.RUnlock()
	if hook != nil {
		hook(absPath, diags)
	}
}

// SetDiagnosticsHook 设置全局诊断回调。
func (p *Provider) SetDiagnosticsHook(hook func(absPath string, diags []lspclient.Diagnostic)) {
	p.diagHookMu.Lock()
	p.diagHook = hook
	p.diagHookMu.Unlock()
}

// DiagnosticsSnapshot 返回当前诊断缓存的副本。
func (p *Provider) DiagnosticsSnapshot() map[string][]lspclient.Diagnostic {
	p.docMu.RLock()
	defer p.docMu.RUnlock()
	out := make(map[string][]lspclient.Diagnostic, len(p.lastDiag))
	for path, diags := range p.lastDiag {
		copyDiags := make([]lspclient.Diagnostic, len(diags))
		copy(copyDiags, diags)
		out[path] = copyDiags
	}
	return out
}

// PushSimulatedContent 使用 didChange 推送模拟内容。
func (p *Provider) PushSimulatedContent(absPath, newText string) error {
	return p.changeDocument(absPath, newText)
}

// changeDocument 发送全文替换模式的 didChange。
func (p *Provider) changeDocument(absPath, newText string) error {
	if !utf8.ValidString(newText) {
		return errInvalidLSPDocumentText
	}
	p.docMu.Lock()
	version := p.docVersions[absPath] + 1
	if err := p.notify("textDocument/didChange", lspclient.DidChangeTextDocumentParams{TextDocument: lspclient.VersionedTextDocumentIdentifier{URI: pathToURI(absPath), Version: version}, ContentChanges: []lspclient.TextDocumentContentChangeEvent{{Text: newText}}}); err != nil {
		p.docMu.Unlock()
		return err
	}
	p.docVersions[absPath] = version
	content := []byte(newText)
	if p.sourceCache == nil {
		p.sourceCache = map[string][]byte{}
	}
	p.sourceCache[absPath] = cloneSource(content)
	if p.openDocs[absPath] {
		if p.openSnapshots == nil {
			p.openSnapshots = map[string][]byte{}
		}
		p.openSnapshots[absPath] = cloneSource(content)
	}
	p.docMu.Unlock()
	return nil
}

// LastDiagnostics 返回指定文件最近一次诊断。
func (p *Provider) LastDiagnostics(absPath string) ([]lspclient.Diagnostic, bool) {
	p.docMu.RLock()
	defer p.docMu.RUnlock()
	items, ok := p.lastDiag[absPath]
	if !ok {
		return nil, false
	}
	out := make([]lspclient.Diagnostic, len(items))
	copy(out, items)
	return out, true
}

// WaitForDiagnostics 等待指定文件下一轮诊断推送。
func (p *Provider) WaitForDiagnostics(absPath string, timeout time.Duration) []lspclient.Diagnostic {
	ch := make(chan []lspclient.Diagnostic, 1)
	p.diagWaitersMu.Lock()
	p.diagWaiters[absPath] = append(p.diagWaiters[absPath], ch)
	p.diagWaitersMu.Unlock()
	select {
	case diags := <-ch:
		return diags
	case <-time.After(timeout):
		if diags, ok := p.LastDiagnostics(absPath); ok {
			return diags
		}
		return nil
	}
}

// isServerExitError 判断错误是否表示底层服务已退出。
func isServerExitError(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	for _, marker := range []string{"LSP server exited", "client is closed", "broken pipe", "connection reset", "use of closed network connection"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// applyRegistrations 应用服务端动态能力注册。
func (p *Provider) applyRegistrations(params json.RawMessage) {
	var payload lspclient.RegistrationParams
	if json.Unmarshal(params, &payload) != nil {
		return
	}
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	for _, item := range payload.Registrations {
		p.dynamicCaps[item.ID] = item
	}
}

// applyUnregistrations 应用服务端动态能力注销。
func (p *Provider) applyUnregistrations(params json.RawMessage) {
	var payload lspclient.UnregistrationParams
	if json.Unmarshal(params, &payload) != nil {
		return
	}
	p.capsMu.Lock()
	defer p.capsMu.Unlock()
	for _, item := range payload.Unregisterations {
		delete(p.dynamicCaps, item.ID)
	}
}
