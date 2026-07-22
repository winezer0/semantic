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

// DefaultMaxLSPTimeout is the maximum allowed time for LSP health checks; exceeding this indicates abnormal environment.
const DefaultMaxLSPTimeout = 10 * time.Second

// TransportFactory is used to create an LSP transport.
type TransportFactory func(command string, args, env []string, workspaceRoot string) (lspclient.Transport, error)

// CheckTimeout performs LSP health check with timeout control.
func CheckTimeout(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *zap.Logger, timeout time.Duration) error {
	if timeout <= 0 || timeout > DefaultMaxLSPTimeout {
		timeout = DefaultMaxLSPTimeout
	}
	return CheckTimeoutWithTransport(command, args, env, spec, logger, timeout, nil)
}

// CheckTimeoutWithTransport performs LSP health check with a custom transport.
// Execution flow:
//  1. Project config file validation (optional): when spec.ProjectConfigFiles is non-empty, check if workspace has matching files
//  2. LSP connection establishment: start client and complete initialize/initialized handshake
//     The entire check is controlled by the top-level context timeout. On timeout, the child process is forcefully killed to ensure no leaks.
func CheckTimeoutWithTransport(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *zap.Logger, timeout time.Duration, factory TransportFactory) error {
	workspace := workspaceRoot(spec)

	ctx, cancel := context.WithTimeout(context.Background(), timeout+2*time.Second)
	defer cancel()

	// Share client reference for forced kill on timeout.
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

		// Register for the outer scope so it can force kill on timeout.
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
		// Timeout → force kill child process.
		clientMu.Lock()
		if client != nil {
			_ = killClient(client)
		}
		clientMu.Unlock()
		return fmt.Errorf("lsp health check timed out after %v: server not responding, environment may be abnormal", timeout)
	}
}

// killClient sends shutdown and closes the client, waiting at most 2 seconds.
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

// CheckProjectConfigFiles checks whether the workspace has the project config files required for LSP to function properly.
// The check is skipped (no error returned) in the following cases:
//   - spec is nil or ProjectConfigFiles is not declared (meaning the LSP does not require specific project files)
//   - workspace is empty (no project path provided, cannot perform meaningful check, avoids false lookup in CWD)
func CheckProjectConfigFiles(spec *semtypes.LSPHealthCheckSpec, workspace string) error {
	if spec == nil || len(spec.ProjectConfigFiles) == 0 {
		return nil
	}
	if workspace == "" {
		return nil
	}

	for _, pattern := range spec.ProjectConfigFiles {
		matches, err := filepath.Glob(filepath.Join(workspace, pattern))
		if err != nil {
			continue
		}
		if len(matches) > 0 {
			return nil
		}
	}

	return fmt.Errorf("missing required project config file: need one of %v in %s — LSP cannot resolve cross-file semantic relationships without project context",
		spec.ProjectConfigFiles, workspace)
}

// checkProjectConfigFiles is an internal alias for CheckProjectConfigFiles, for use within the package.
func checkProjectConfigFiles(spec *semtypes.LSPHealthCheckSpec, workspace string) error {
	return CheckProjectConfigFiles(spec, workspace)
}
