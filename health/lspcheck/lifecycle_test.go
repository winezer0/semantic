package lspcheck

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/processkit/processrunner"
	"github.com/winezer0/semantic/health/cmdcheck"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

// TestLifecycle verifies resource ownership with the shared Vulndemo fixture.
func TestLifecycle(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "lifecycle.exe")
	build := exec.Command("go", "build", "-o", binary, "../../../vulndemo/others/process-lifecycle/main.go")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fixture: %v\n%s", err, output)
	}
	for _, behavior := range []string{"normal", "delayed-shutdown", "fail-initialize", "ignore-initialize", "ignore-shutdown"} {
		t.Run(behavior, func(t *testing.T) {
			dir := t.TempDir()
			err := CheckTimeout(binary, []string{"-directory", dir, "-behavior", behavior}, nil, &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}, nil, 150*time.Millisecond)
			if (behavior == "normal" || behavior == "delayed-shutdown") && err != nil {
				t.Fatal(err)
			}
			if behavior != "normal" && behavior != "delayed-shutdown" && err == nil {
				t.Fatal("expected protocol failure")
			}
			assertFixtureExited(t, dir, "lsp")
			if err := os.RemoveAll(dir); err != nil {
				t.Fatalf("workspace still held: %v", err)
			}
		})
	}
	t.Run("LSP launcher tree", func(t *testing.T) {
		dir := t.TempDir()
		if err := CheckTimeout(binary, []string{"-mode", "lsp-launcher", "-directory", dir}, nil, &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}, nil, time.Second); err != nil {
			t.Fatal(err)
		}
		assertFixtureExited(t, dir, "lsp-launcher")
		assertFixtureExited(t, dir, "lsp")
	})
	t.Run("late client after cancellation", func(t *testing.T) {
		dir := t.TempDir()
		factory := func(command string, args, env []string, root string) (lspclient.Transport, error) {
			time.Sleep(100 * time.Millisecond)
			return &lspclient.SpawnTransport{Command: command, Args: args, WorkspaceRoot: root}, nil
		}
		err := CheckTimeoutWithTransport(binary, []string{"-directory", dir}, nil, &semtypes.LSPHealthCheckSpec{WorkspaceRoot: dir}, nil, 20*time.Millisecond, factory)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("late result: %v", err)
		}
		assertFixtureExited(t, dir, "lsp")
	})
	for _, panicWrite := range []bool{false, true} {
		t.Run("notification failure panic="+strconv.FormatBool(panicWrite), func(t *testing.T) {
			dir := t.TempDir()
			transport := &failingTransport{Transport: &lspclient.SpawnTransport{Command: binary, Args: []string{"-directory", dir}, WorkspaceRoot: dir}, panicWrite: panicWrite}
			err := CheckContext(t.Context(), Request{Factory: func(string, []string, []string, string) (lspclient.Transport, error) { return transport, nil }})
			if err == nil || !strings.Contains(err.Error(), notificationFailure.Error()) || !errors.Is(err, cleanupFailure) {
				t.Fatalf("combined check and cleanup error=%v", err)
			}
			if !transport.stopped.Load() {
				t.Fatal("returned before cleanup")
			}
			assertFixtureExited(t, dir, "lsp")
		})
	}
	t.Run("cancel during initialization", func(t *testing.T) {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		go func() { time.Sleep(100 * time.Millisecond); cancel() }()
		err := CheckContext(ctx, Request{Command: binary, Args: []string{"-directory", dir, "-behavior", "ignore-initialize"}})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation=%v", err)
		}
		assertFixtureExited(t, dir, "lsp")
	})
	t.Run("concurrent shutdown", func(t *testing.T) {
		dir := t.TempDir()
		client, err := lspclient.NewClient(binary, []string{"-directory", dir}, nil, dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Abort() })
		if err := client.Call("initialize", map[string]any{}, nil); err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for range 10 {
			group.Go(func() {
				if err := client.Shutdown(); err != nil {
					t.Error(err)
				}
			})
		}
		group.Wait()
		assertFixtureExited(t, dir, "lsp")
	})
	t.Run("interactive stdio", func(t *testing.T) {
		handle, streams, err := processrunner.StartStdio(t.Context(), processrunner.Invocation{Binary: binary, Args: []string{"-mode", "echo"}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(handle.Stop)
		const message = "protocol bytes remain complete"
		if _, err := io.WriteString(streams.Stdin, message); err != nil {
			t.Fatal(err)
		}
		body := make([]byte, len(message))
		if _, err := io.ReadFull(streams.Stdout, body); err != nil {
			t.Fatal(err)
		}
		if string(body) != message {
			t.Fatalf("echo %q", body)
		}
		_ = streams.Stdin.Close()
		if _, err := handle.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
	for _, role := range []string{"launcher", "launcher-exit"} {
		t.Run(role, func(t *testing.T) {
			dir := t.TempDir()
			handle, err := processrunner.Start(t.Context(), processrunner.Invocation{Binary: binary, Args: []string{"-mode", role, "-directory", dir}, Directory: dir}, processrunner.RunOptions{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(handle.Stop)
			waitIdentity(t, dir, "heartbeat")
			if role == "launcher" {
				handle.Stop()
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			_, err = handle.Wait(ctx)
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			assertFixtureExited(t, dir, "heartbeat")
			assertFixtureExited(t, dir, role)
		})
	}
	t.Run("command output", func(t *testing.T) {
		if err := cmdcheck.TryRunCmd(binary, []string{"-mode", "output"}, "fixture healthy", "", time.Second); err != nil {
			t.Fatal(err)
		}
		if err := cmdcheck.TryRunCmd(binary, []string{"-mode", "failed"}, "fixture failed", "", time.Second); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("command timeout drains tree", func(t *testing.T) {
		dir := t.TempDir()
		if err := cmdcheck.TryRunCmd(binary, []string{"-mode", "launcher", "-directory", dir}, "", "", 200*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		assertFixtureExited(t, dir, "launcher")
		assertFixtureExited(t, dir, "heartbeat")
	})
	t.Run("command cancellation drains tree", func(t *testing.T) {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- cmdcheck.Check(ctx, cmdcheck.Request{Invocation: processrunner.Invocation{Binary: binary, Args: []string{"-mode", "launcher", "-directory", dir}}})
		}()
		waitIdentity(t, dir, "heartbeat")
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel result=%v", err)
		}
		assertFixtureExited(t, dir, "launcher")
		assertFixtureExited(t, dir, "heartbeat")
	})
	t.Run("quick start drains tree", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("PROCESS_LIFECYCLE_MODE", "launcher")
		t.Setenv("PROCESS_LIFECYCLE_DIRECTORY", dir)
		if err := cmdcheck.QuickStart(binary, time.Second, 200*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		assertFixtureExited(t, dir, "launcher")
		assertFixtureExited(t, dir, "heartbeat")
	})
	t.Run("nested owned jobs", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("nested Job containment is a Windows guarantee; independent Unix process groups are not nested")
		}
		dir := t.TempDir()
		handle, err := processrunner.Start(t.Context(), processrunner.Invocation{Binary: binary, Args: []string{"-mode", "owner", "-directory", dir}, Directory: dir}, processrunner.RunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(handle.Stop)
		waitIdentity(t, dir, "heartbeat")
		handle.Stop()
		_, err = handle.Wait(t.Context())
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		for _, role := range []string{"owner", "launcher", "heartbeat"} {
			assertFixtureExited(t, dir, role)
		}
	})
	t.Run("owner killed", func(t *testing.T) {
		if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
			t.Skip("processkit does not guarantee owner-death cleanup on this platform")
		}
		dir := t.TempDir()
		owner := exec.Command(binary, "-mode", "owner", "-directory", dir)
		if err := owner.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = owner.Process.Kill() })
		waitIdentity(t, dir, "heartbeat")
		if err := owner.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = owner.Wait()
		for _, role := range []string{"owner", "launcher", "heartbeat"} {
			assertFixtureExited(t, dir, role)
		}
	})
	t.Run("external service survives", testExternalService)
}

// waitIdentity waits for a fixture to record its own process identity.
func waitIdentity(t *testing.T, directory, role string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(filepath.Join(directory, role+".pid"))
		if err == nil {
			pid, err := strconv.Atoi(strings.TrimSpace(string(body)))
			if err == nil {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fixture %s did not publish identity", role)
	return 0
}

// assertFixtureExited checks the fixture's recorded process, never a process name.
func assertFixtureExited(t *testing.T, directory, role string) {
	t.Helper()
	assertPIDExited(t, waitIdentity(t, directory, role))
}

// testExternalService verifies that DialTransport only closes its own connection.
func testExternalService(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() { conn, _ := listener.Accept(); accepted <- conn }()
	client, err := lspclient.NewClientWithTransport(&lspclient.DialTransport{Network: "tcp", Address: listener.Addr().String()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	peer := <-accepted
	defer peer.Close()
	if err := client.Shutdown(); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatalf("external listener stopped: %v", err)
	}
	conn.Close()
}
