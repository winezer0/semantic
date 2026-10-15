package lspprovider

import (
	"sync"
	"testing"

	"github.com/winezer0/semantic/semtypes"
)

// TestRefreshSpecIndexesConcurrentAccess verifies index replacement and lookup are race-free.
func TestRefreshSpecIndexesConcurrentAccess(t *testing.T) {
	t.Cleanup(func() { RefreshSpecIndexes(DefaultLSPConfigs()) })
	specs := []semtypes.LSPProviderConfig{{
		ProviderConfigEntry: semtypes.ProviderConfigEntry{Name: "fixture", Priority: 1},
		Extensions:          []string{".fixture"},
	}}
	RefreshSpecIndexes(specs)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 100 {
				RefreshSpecIndexes(specs)
			}
		}()
	}
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 100 {
				if spec := SpecForExtension("fixture"); spec == nil || spec.Name != "fixture" {
					t.Errorf("extension lookup = %+v", spec)
				}
				if spec := SpecByName("fixture"); spec == nil || spec.Name != "fixture" {
					t.Errorf("name lookup = %+v", spec)
				}
			}
		}()
	}
	workers.Wait()
	specs[0].Name = "changed"
	if spec := SpecByName("fixture"); spec == nil || spec.Name != "fixture" {
		t.Fatalf("published configuration changed with caller: %+v", spec)
	}
}
