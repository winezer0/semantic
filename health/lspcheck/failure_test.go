package lspcheck

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

var (
	notificationFailure = errors.New("fixture initialized notification failure")
	cleanupFailure      = errors.New("fixture cleanup failure")
)

type failingTransport struct {
	lspclient.Transport
	panicWrite bool
	stopped    atomic.Bool
}

type failingWriter struct {
	io.WriteCloser
	panicWrite bool
}

// Start wraps the shared fixture transport without reimplementing the LSP protocol.
func (transport *failingTransport) Start() (io.WriteCloser, io.Reader, error) {
	writer, reader, err := transport.Transport.Start()
	return &failingWriter{WriteCloser: writer, panicWrite: transport.panicWrite}, reader, err
}

// Stop preserves a simulated cleanup failure after the underlying resource is released.
func (transport *failingTransport) Stop() error {
	err := transport.Transport.Stop()
	transport.stopped.Store(true)
	return errors.Join(err, cleanupFailure)
}

// Write injects a failure only for the initialized notification payload.
func (writer *failingWriter) Write(body []byte) (int, error) {
	if strings.Contains(string(body), "initialized") {
		if writer.panicWrite {
			panic(notificationFailure)
		}
		return 0, notificationFailure
	}
	return writer.WriteCloser.Write(body)
}

// TestCheckContextCanceled verifies that pre-start cancellation cannot lose ownership.
func TestCheckContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := CheckContext(ctx, Request{Command: "nonexistent-controlled-fixture"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check=%v", err)
	}
}

// TestFactoryPanic verifies panic conversion and bounded completion without a client.
func TestFactoryPanic(t *testing.T) {
	err := CheckTimeoutWithTransport("", nil, nil, nil, nil, time.Second, func(string, []string, []string, string) (lspclient.Transport, error) { panic("fixture factory panic") })
	if err == nil || !strings.Contains(err.Error(), "fixture factory panic") {
		t.Fatalf("panic result=%v", err)
	}
}

// TestProjectConfiguration verifies missing, malformed and matching workspace declarations.
func TestProjectConfiguration(t *testing.T) {
	root := t.TempDir()
	spec := &semtypes.LSPHealthCheckSpec{ProjectConfigFiles: []string{"[invalid", "*.csproj"}}
	if err := CheckProjectConfigFiles(spec, root); err == nil {
		t.Fatal("missing configuration accepted")
	}
	if err := os.WriteFile(filepath.Join(root, "fixture.csproj"), []byte("<Project/>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckProjectConfigFiles(spec, root); err != nil {
		t.Fatal(err)
	}
	if err := checkProjectConfigFiles(spec, ""); err != nil {
		t.Fatal(err)
	}
	if err := CheckProjectConfigFiles(nil, root); err != nil {
		t.Fatal(err)
	}
	if err := CheckProjectConfigFiles(&semtypes.LSPHealthCheckSpec{}, root); err != nil {
		t.Fatal(err)
	}
	options := []byte(`{"fixture":true}`)
	params := defaultInitializeParams(&semtypes.LSPHealthCheckSpec{WorkspaceRoot: root, InitializationOptions: options})
	if params.Capabilities.Workspace == nil || params.Capabilities.Workspace.Configuration {
		t.Fatal("health probe advertised an unimplemented configuration handler")
	}
	options[0] = 'x'
	if string(params.InitializationOptions) != `{"fixture":true}` {
		t.Fatalf("initialization options aliased: %s", params.InitializationOptions)
	}
	if err := killClient(nil); err != nil {
		t.Fatal(err)
	}
}
