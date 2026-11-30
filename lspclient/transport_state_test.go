package lspclient

import (
	"sync"
	"testing"
)

// TestStoppedTransportCannotStart makes a concurrent Stop linearizable before startup.
func TestStoppedTransportCannotStart(t *testing.T) {
	for _, transport := range []Transport{&SpawnTransport{}, &DialTransport{}} {
		var callers sync.WaitGroup
		for range 12 {
			callers.Go(func() {
				if err := transport.Stop(); err != nil {
					t.Error(err)
				}
			})
		}
		callers.Wait()
		if _, _, err := transport.Start(); err == nil || err.Error() != transportStoppedMessage {
			t.Fatalf("stopped transport startup: %v", err)
		}
	}
}
