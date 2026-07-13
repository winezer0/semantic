package lspcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// DefaultMaxLSPTimeout LSP 健康检查最大允许耗时，超时说明环境异常。
const DefaultMaxLSPTimeout = 10 * time.Second

// TransportFactory 用于创建 LSP 传输。
type TransportFactory func(command string, args, env []string, workspaceRoot string) (lspclient.Transport, error)

// CheckTimeout 使用超时控制执行 LSP 健康检查。
func CheckTimeout(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *zap.Logger, timeout time.Duration) error {
	if timeout <= 0 || timeout > DefaultMaxLSPTimeout {
		timeout = DefaultMaxLSPTimeout
	}
	return CheckTimeoutWithTransport(command, args, env, spec, logger, timeout, nil)
}

// CheckTimeoutWithTransport 使用自定义传输执行 LSP 健康检查。
// 整个检查过程受顶层 context 超时控制。超时时强制 kill 子进程，确保不泄露。
func CheckTimeoutWithTransport(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *zap.Logger, timeout time.Duration, factory TransportFactory) error {
	workspace := workspaceRoot(spec)

	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()

	// 共享 client 引用，供超时路径强制 kill
	var (
		clientMu sync.Mutex
		client   *lspclient.Client
	)

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("lsp health check panicked: %v", r)
			}
		}()

		var c *lspclient.Client
		var err error
		if factory != nil {
			transport, transportErr := factory(command, args, env, workspace)
			if transportErr != nil {
				done <- fmt.Errorf("start lsp client: %w", transportErr)
				return
			}
			c, err = lspclient.NewClientWithTransport(transport, logger)
		} else {
			c, err = lspclient.NewClient(command, args, env, workspace, logger)
		}
		if err != nil {
			done <- fmt.Errorf("start lsp client: %w", err)
			return
		}

		// 注册给外层，超时时可强制 kill
		clientMu.Lock()
		client = c
		clientMu.Unlock()

		c.CallTimeout = timeout
		params := defaultInitializeParams(spec)
		if err := c.Call("initialize", params, &lspclient.InitializeResult{}); err != nil {
			_ = c.Shutdown()
			select {
			case done <- fmt.Errorf("initialize: %w", err):
			default:
			}
			return
		}
		if err := c.Notify("initialized", struct{}{}); err != nil {
			_ = c.Shutdown()
			select {
			case done <- fmt.Errorf("initialized: %w", err):
			default:
			}
			return
		}
		done <- nil
		_ = c.Shutdown()
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		// 超时 → 强制 kill 子进程
		clientMu.Lock()
		if client != nil {
			_ = killClient(client)
		}
		clientMu.Unlock()
		return fmt.Errorf("lsp health check timed out after %v: server not responding, environment may be abnormal", timeout)
	}
}

// killClient 发送 shutdown 并关闭客户端，最大等待 2 秒。
func killClient(client *lspclient.Client) error {
	if client == nil {
		return nil
	}
	ch := make(chan error, 1)
	go func() {
		ch <- client.Shutdown()
	}()
	select {
	case err := <-ch:
		return err
	case <-time.After(2 * time.Second):
		return nil
	}
}

func workspaceRoot(spec *semtypes.LSPHealthCheckSpec) string {
	if spec != nil && spec.WorkspaceRoot != "" {
		return spec.WorkspaceRoot
	}
	return "."
}

func defaultInitializeParams(spec *semtypes.LSPHealthCheckSpec) lspclient.InitializeParams {
	root := workspaceRoot(spec)
	params := lspclient.InitializeParams{
		ProcessID:        0,
		RootURI:          pathToURI(root),
		WorkspaceFolders: []lspclient.WorkspaceFolder{{URI: pathToURI(root), Name: filepath.Base(root)}},
		Capabilities: lspclient.ClientCapabilities{
			Workspace: &lspclient.WorkspaceClientCapabilities{
				ApplyEdit:        true,
				WorkspaceFolders: true,
				Configuration:    true,
				ExecuteCommand:   &lspclient.ExecuteCommandCapability{DynamicRegistration: true},
			},
			TextDocument: lspclient.TextDocumentClientCapabilities{
				Synchronization:    &lspclient.SynchronizationCapability{DynamicRegistration: true},
				Implementation:     &lspclient.ImplementationCapability{DynamicRegistration: true},
				References:         &lspclient.ReferencesCapability{DynamicRegistration: true},
				Definition:         &lspclient.DefinitionCapability{DynamicRegistration: true},
				Hover:              &lspclient.HoverCapability{ContentFormat: []string{"plaintext"}},
				CallHierarchy:      &lspclient.CallHierarchyCapability{DynamicRegistration: true},
				TypeHierarchy:      &lspclient.TypeHierarchyCapability{DynamicRegistration: true},
				PublishDiagnostics: &lspclient.PublishDiagnosticsCapability{RelatedInformation: true, VersionSupport: true},
			},
		},
	}
	if spec != nil && len(spec.InitializationOptions) > 0 {
		params.InitializationOptions = append(json.RawMessage(nil), spec.InitializationOptions...)
	}
	return params
}

func pathToURI(path string) string {
	return "file:///" + filepath.ToSlash(filepath.Clean(path))
}
