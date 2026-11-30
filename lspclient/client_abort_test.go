package lspclient

import (
	"bufio"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type firstCloseFailure struct {
	count   atomic.Int32
	failure error
}

// Write satisfies the protocol writer without performing I/O.
func (*firstCloseFailure) Write(data []byte) (int, error) { return len(data), nil }

// Close fails only once, exposing lost cleanup errors under repeated Abort calls.
func (writer *firstCloseFailure) Close() error {
	if writer.count.Add(1) == 1 {
		return writer.failure
	}
	return nil
}

// TestAbortRetainsFirstCleanupFailure shares one result across abort and shutdown callers.
func TestAbortRetainsFirstCleanupFailure(t *testing.T) {
	failure := errors.New("injected first close failure")
	writer := &firstCloseFailure{failure: failure}
	client := NewClientFromPipes(writer, bufio.NewReader(strings.NewReader("")), nil)
	var group sync.WaitGroup
	for range 12 {
		group.Go(func() {
			if err := client.Abort(); !errors.Is(err, failure) {
				t.Errorf("lost cleanup failure: %v", err)
			}
		})
	}
	group.Wait()
	if err := client.Shutdown(); !errors.Is(err, failure) {
		t.Fatalf("Shutdown lost cleanup failure: %v", err)
	}
	if count := writer.count.Load(); count != 1 {
		t.Fatalf("Close called %d times", count)
	}
}
