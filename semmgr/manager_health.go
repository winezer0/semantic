package semmgr

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/winezer0/semantic/semtypes"
)

const (
	managerClosingMessage       = "semantic manager is closing"
	probeCleanupDeadlineMessage = "semantic health cleanup deadline exceeded; probe owner retained"
	probePanicMessage           = "semantic health probe panicked: %v"
)

const (
	healthSuccessTTL = 5 * time.Minute
	healthFailureTTL = time.Second
)

type healthProbe struct {
	done       chan struct{}
	err        error
	expires    time.Time
	generation uint64
}

// checkProvider coalesces probes by configuration, environment and workspace.
// Canceled callers leave the probe owner responsible for cleanup and publication.
func (m *Manager) checkProvider(ctx context.Context, provider semtypes.Provider, root string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	environment := os.Environ()
	sort.Strings(environment)
	identity := any(provider.Name())
	if source, ok := provider.(interface{ HealthIdentity() any }); ok {
		identity = source.HealthIdentity()
	}
	payload, err := json.Marshal([]any{m.config, provider.Name(), identity, environment, abs})
	if err != nil {
		return err
	}
	key := fmt.Sprintf("%x", sha256.Sum256(payload))
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return errors.New(managerClosingMessage)
	}
	for cachedKey, cached := range m.probes {
		if !cached.expires.IsZero() && time.Now().After(cached.expires) {
			delete(m.probes, cachedKey)
		}
	}
	probe := m.probes[key]
	if probe == nil {
		probe = &healthProbe{done: make(chan struct{}), generation: m.healthGeneration}
		m.probes[key] = probe
		m.probeWorkers.Add(1)
		go m.runHealthProbe(provider, abs, probe)
	}
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		select {
		case <-probe.done:
			return errors.Join(ctx.Err(), probe.err)
		case <-timer.C:
			return errors.Join(ctx.Err(), errors.New(probeCleanupDeadlineMessage))
		}
	case <-probe.done:
		return probe.err
	}
}

// runHealthProbe publishes health only after the provider has completed cleanup.
func (m *Manager) runHealthProbe(provider semtypes.Provider, root string, probe *healthProbe) {
	defer m.probeWorkers.Done()
	err := runProviderHealth(provider, root)
	m.mu.Lock()
	defer m.mu.Unlock()
	probe.err = err
	ttl := healthSuccessTTL
	if err != nil {
		ttl = healthFailureTTL
	}
	probe.expires = time.Now().Add(ttl)
	if probe.generation == m.healthGeneration {
		m.healthCache[provider.Name()] = err
	}
	close(probe.done)
}

// InvalidateHealth clears completed results after explicit configuration changes.
// Running probes retain ownership and existing waiters until cleanup finishes.
func (m *Manager) InvalidateHealth() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.probes = make(map[string]*healthProbe)
	m.healthGeneration++
	m.healthCache = make(map[string]error)
}

// runProviderHealth converts provider panics into retryable health failures.
func runProviderHealth(provider semtypes.Provider, root string) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf(probePanicMessage, value)
		}
	}()
	return provider.HealthCheck(root)
}
