//go:build unix

package lspcheck

import (
	"errors"
	"syscall"
	"testing"
	"time"
)

// assertPIDExited checks that one fixture-owned process is no longer running.
func assertPIDExited(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fixture PID %d did not exit", pid)
}
