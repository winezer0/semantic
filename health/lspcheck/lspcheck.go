package lspcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

const (
	checkPanicMessage        = "lsp health check panicked: %v"
	startClientMessage       = "start lsp client: %w"
	initializeFailureMessage = "initialize: %w"
	cleanupDeadlineMessage   = "lsp cleanup deadline exceeded; cleanup owner retained"
	cleanupPanicMessage      = "lsp cleanup panicked: %v"
)

// DefaultMaxLSPTimeout is the maximum allowed time for LSP health checks; exceeding this indicates abnormal environment.
const DefaultMaxLSPTimeout = 10 * time.Second

// TransportFactory is used to create an LSP transport.
type TransportFactory func(command string, args, env []string, workspaceRoot string) (lspclient.Transport, error)

// CheckTimeout performs LSP health check with timeout control.
func CheckTimeout(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *slog.Logger, timeout time.Duration) error {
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
func CheckTimeoutWithTransport(command string, args, env []string, spec *semtypes.LSPHealthCheckSpec, logger *slog.Logger, timeout time.Duration, factory TransportFactory) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return CheckContext(ctx, Request{Command: command, Args: args, Env: env, Spec: spec, Logger: logger, Factory: factory})
}

const cleanupTimeout = 20 * time.Second

// Request configures one cancellable LSP health check.
type Request struct {
	Command   string
	Args, Env []string
	Spec      *semtypes.LSPHealthCheckSpec
	Logger    *slog.Logger
	Factory   TransportFactory
}

// CheckContext retains ownership even when a custom factory completes after cancellation.
func CheckContext(ctx context.Context, request Request) error {
	ctx, cancel := context.WithTimeout(ctx, DefaultMaxLSPTimeout)
	defer cancel()
	var mu sync.Mutex
	var client *lspclient.Client
	finished := make(chan error, 1)
	executed := make(chan struct{})
	go func() {
		var checkErr error
		var transport lspclient.Transport
		defer func() {
			if value := recover(); value != nil {
				checkErr = fmt.Errorf(checkPanicMessage, value)
			}
			close(executed)
			mu.Lock()
			c := client
			mu.Unlock()
			checkErr = errors.Join(checkErr, cleanupClient(c, transport))
			finished <- checkErr
		}()
		workspace := workspaceRoot(request.Spec)
		var c *lspclient.Client
		var err error
		if request.Factory != nil {
			transport, err = request.Factory(request.Command, request.Args, request.Env, workspace)
			if err == nil {
				c, err = lspclient.NewClientWithTransport(transport, request.Logger)
			}
		} else {
			c, err = lspclient.NewClient(request.Command, request.Args, request.Env, workspace, request.Logger)
		}
		mu.Lock()
		client = c
		mu.Unlock()
		if err != nil {
			checkErr = fmt.Errorf(startClientMessage, err)
			return
		}
		if ctx.Err() != nil {
			checkErr = ctx.Err()
			return
		}
		c.CallTimeout = min(DefaultMaxLSPTimeout, time.Until(deadline(ctx)))
		if err = c.Call(lspclient.MethodInitialize, defaultInitializeParams(request.Spec), &lspclient.InitializeResult{}); err != nil {
			checkErr = fmt.Errorf(initializeFailureMessage, err)
			return
		}
		checkErr = c.Notify(lspclient.MethodInitialized, struct{}{})
	}()
	var executionErr error
	select {
	case <-executed:
	case <-ctx.Done():
		executionErr = ctx.Err()
		mu.Lock()
		c := client
		mu.Unlock()
		if c != nil {
			go c.Abort()
		}
	}
	timer := time.NewTimer(cleanupTimeout)
	defer timer.Stop()
	select {
	case err := <-finished:
		return errors.Join(executionErr, err)
	case <-timer.C:
		return errors.Join(executionErr, errors.New(cleanupDeadlineMessage))
	}
}

// cleanupClient converts cleanup panics into explicit failures for the caller.
func cleanupClient(client *lspclient.Client, transport lspclient.Transport) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf(cleanupPanicMessage, value)
		}
	}()
	if client != nil {
		return client.Shutdown()
	}
	if transport != nil {
		return transport.Stop()
	}
	return nil
}

// deadline returns the execution deadline used for the initialization call.
func deadline(ctx context.Context) time.Time {
	value, _ := ctx.Deadline()
	return value
}

// killClient waits for transport resource cleanup.
func killClient(client *lspclient.Client) error {
	if client == nil {
		return nil
	}
	return client.Abort()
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
				// The lightweight probe does not serve workspace/configuration requests.
				Configuration:  false,
				ExecuteCommand: &lspclient.ExecuteCommandCapability{DynamicRegistration: true},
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
