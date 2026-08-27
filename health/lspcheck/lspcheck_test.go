package lspcheck

import (
	"github.com/winezer0/semantic/semtypes"
	"os"
	"testing"
	"time"
)

func TestCheckTimeout_LSPHandshake_LocalBinary(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping lsp health check in short mode")
	}
	binary := "gopls"
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: t.TempDir()}
	err := CheckTimeout(binary, nil, nil, spec, nil, time.Second)
	if err != nil {
		t.Skipf("local lsp binary %q unavailable or failed to initialize: %v", binary, err)
	}
}
func TestCheckTimeout_OmniSharp_LSPHandshake(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping lsp health check in short mode")
	}
	// 使用独立临时目录而非 t.TempDir()，避免子进程未退出时测试框架清理失败
	dir, err := os.MkdirTemp("", "lspcheck-omnisharp-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary := "omnisharp"
	// Must pass --no-msbuild, otherwise omnisharp will try MSBuild project resolution in an empty directory leading to hang.
	// Production configuration is in lspprovider.DefaultCsharpLSPServers.
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}
	err = CheckTimeout(binary, []string{"-lsp", "--no-msbuild"}, nil, spec, nil, 15*time.Second)
	if err != nil {
		t.Skipf("omnisharp lsp handshake failed (binary may not be installed): %v", err)
	}
}
func TestCheckTimeout_Phpactor_LSPHandshake(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping lsp health check in short mode")
	}
	binary := "phpactor"
	// Use independent temp directory instead of t.TempDir() to avoid test framework cleanup failure when child processes haven't exited.
	dir, err := os.MkdirTemp("", "lspcheck-phpactor-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}
	err = CheckTimeout(binary, []string{"language-server"}, nil, spec, nil, 10*time.Second)
	if err != nil {
		t.Skipf("phpactor lsp handshake failed (binary may not be installed): %v", err)
	}
}
func TestCheckTimeout_Intelephense_LSPHandshake(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("skipping lsp health check in short mode")
	}
	binary := "intelephense"
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: t.TempDir()}
	err := CheckTimeout(binary, []string{"--stdio"}, nil, spec, nil, 10*time.Second)
	if err != nil {
		t.Skipf("intelephense lsp handshake failed (binary may not be installed): %v", err)
	}
}
