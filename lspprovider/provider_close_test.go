package lspprovider

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/winezer0/semantic/lspclient"
)

// TestCloseJoinsLateInitialization prevents publication after Close returns.
func TestCloseJoinsLateInitialization(t *testing.T) {
	p := NewProvider("fixture", nil, []string{"go"}, 1, nil)
	client, _, _, cleanup := newPipedClient(t)
	defer cleanup()
	entered, release := make(chan struct{}), make(chan struct{})
	p.connectOnce = func(string) error { close(entered); <-release; p.setClient(client); return nil }
	root := t.TempDir()
	connected, closed := make(chan error, 1), make(chan error, 1)
	go func() { connected <- p.EnsureClient(root) }()
	<-entered
	go func() { closed <- p.Close() }()
	deadline := time.Now().Add(time.Second)
	for !p.closing.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !p.closing.Load() {
		t.Fatal("Close did not start")
	}
	select {
	case err := <-closed:
		t.Fatalf("Close returned before initialization: %v", err)
	default:
	}
	close(release)
	<-connected
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.Done():
	default:
		t.Fatal("late client survived Close")
	}
	if err := p.EnsureClient(root); !errors.Is(err, errProviderClosed) {
		t.Fatalf("reopened: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
}

type cleanupFailureTransport struct {
	input   io.WriteCloser
	output  io.Reader
	failure error
}

// Start returns deterministic in-memory streams for a failed cleanup owner.
func (transport *cleanupFailureTransport) Start() (io.WriteCloser, io.Reader, error) {
	return transport.input, transport.output, nil
}

// Stop preserves the injected failure on every retry.
func (transport *cleanupFailureTransport) Stop() error { return transport.failure }

// SendsShutdown disables protocol handshakes in this cleanup-only test.
func (*cleanupFailureTransport) SendsShutdown() bool { return false }

// Description identifies the injected transport.
func (*cleanupFailureTransport) Description() string { return "cleanup failure" }

// TestReconnectRetainsFailedCleanup keeps ownership instead of discarding a failed client.
func TestReconnectRetainsFailedCleanup(t *testing.T) {
	input, writer := io.Pipe()
	reader, output := io.Pipe()
	defer input.Close()
	defer writer.Close()
	defer reader.Close()
	defer output.Close()
	failure := errors.New("unconfirmed cleanup")
	client, err := lspclient.NewClientWithTransport(&cleanupFailureTransport{input: writer, output: reader, failure: failure}, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.SimulateServerExit()
	p := NewProvider("fixture", nil, nil, 1, nil)
	p.setClient(client)
	if err := p.EnsureClient(t.TempDir()); !errors.Is(err, failure) {
		t.Fatalf("lost cleanup error: %v", err)
	}
	if p.Client() != client {
		t.Fatal("failed owner discarded")
	}
	if err := p.Close(); !errors.Is(err, failure) {
		t.Fatalf("Close lost cleanup error: %v", err)
	}
}

// TestProgressWaitEndsOnClose leaves no detached condition waiter behind.
func TestProgressWaitEndsOnClose(t *testing.T) {
	p := NewProvider("fixture", nil, nil, 1, nil)
	p.initTimeout = time.Hour
	p.activeProgress["index"] = true
	done := make(chan error, 1)
	go func() { done <- p.WaitUntilReady() }()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, errProviderClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("progress waiter survived Close")
	}
}

// TestCloseInterruptsInitializingClient waits for the pending transport to shut down.
func TestCloseInterruptsInitializingClient(t *testing.T) {
	p := NewProvider("fixture", nil, nil, 1, nil)
	client, _, _, cleanup := newPipedClient(t)
	defer cleanup()
	entered := make(chan struct{})
	p.connectOnce = func(string) error {
		p.setPendingClient(client)
		defer p.setPendingClient(nil)
		close(entered)
		<-client.Done()
		return errProviderClosed
	}
	done := make(chan error, 1)
	root := t.TempDir()
	go func() { done <- p.EnsureClient(root) }()
	<-entered
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errProviderClosed) {
		t.Fatal(err)
	}
	select {
	case <-p.lifecycleContext().Done():
	default:
		t.Fatal("startup context survived Close")
	}
	var zero Provider
	if err := zero.Close(); err != nil {
		t.Fatal(err)
	}
}
