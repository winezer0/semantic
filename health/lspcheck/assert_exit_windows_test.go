//go:build windows

package lspcheck

import (
	"golang.org/x/sys/windows"
	"testing"
)

// assertPIDExited checks kernel exit state for one fixture-owned identity.
func assertPIDExited(t *testing.T, pid int) {
	t.Helper()
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err == windows.ERROR_INVALID_PARAMETER {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(process)
	state, err := windows.WaitForSingleObject(process, 3000)
	if err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("fixture PID %d did not exit: state=%d err=%v", pid, state, err)
	}
}
