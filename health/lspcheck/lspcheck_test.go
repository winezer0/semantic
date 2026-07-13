package lspcheck

import (
	"os"
	"testing"
	"time"

	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

func TestCheckTimeout_LSPHandshake_LocalBinary(t *testing.T) {
	binary := "gopls"
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: t.TempDir()}
	err := CheckTimeout(binary, nil, nil, spec, zap.NewNop(), time.Second)
	if err != nil {
		t.Skipf("local lsp binary %q unavailable or failed to initialize: %v", binary, err)
	}
}

func TestCheckTimeout_OmniSharp_LSPHandshake(t *testing.T) {
	binary := "omnisharp"
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: t.TempDir()}
	err := CheckTimeout(binary, []string{"-lsp"}, nil, spec, zap.NewNop(), 15*time.Second)
	if err != nil {
		t.Fatalf("omnisharp lsp handshake failed: %v", err)
	}
}

func TestCheckTimeout_Phpactor_LSPHandshake(t *testing.T) {
	binary := "phpactor"
	// 使用独立临时目录而非 t.TempDir()，避免子进程未退出时测试框架清理失败
	dir, err := os.MkdirTemp("", "lspcheck-phpactor-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}
	err = CheckTimeout(binary, []string{"language-server"}, nil, spec, zap.NewNop(), 10*time.Second)
	if err != nil {
		t.Skipf("phpactor lsp handshake failed (binary may not be installed): %v", err)
	}
}

func TestCheckTimeout_Intelephense_LSPHandshake(t *testing.T) {
	binary := "intelephense"
	spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: t.TempDir()}
	err := CheckTimeout(binary, []string{"--stdio"}, nil, spec, zap.NewNop(), 10*time.Second)
	if err != nil {
		t.Skipf("intelephense lsp handshake failed (binary may not be installed): %v", err)
	}
}
