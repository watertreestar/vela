package artifact

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
)

func (m *Manager) StorageProviders() []domain.StorageProviderSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]domain.StorageProviderSnapshot, 0, len(m.providerSnapshots))
	for _, snapshot := range m.providerSnapshots {
		if snapshot.Settings.Backend == "local" {
			snapshot.DataDir, _ = filepath.Abs(snapshot.DataDir)
		} else {
			snapshot.DataDir = ""
		}
		result = append(result, snapshot)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

// Restore metadata without contacting old endpoints. Cached current stores take
// precedence (including freshly rotated credentials); missing stores load lazily.
func (m *Manager) RestoreStorageProviders(providers []domain.StorageProviderSnapshot) error {
	seen := map[string]bool{}
	for _, p := range providers {
		if !strings.HasPrefix(p.ID, "storage-") || seen[p.ID] {
			return fmt.Errorf("invalid or duplicate storage provider ID")
		}
		if p.Settings.Backend != "local" && p.Settings.Backend != "s3" && p.Settings.Backend != "astrum" {
			return fmt.Errorf("invalid storage provider backend")
		}
		if p.Settings.Backend == "local" && !filepath.IsAbs(p.DataDir) {
			return fmt.Errorf("historical local provider requires absolute dataDir")
		}
		if p.Purpose != "" && p.Purpose != "component-input" && p.Purpose != "component-input-legacy" {
			return fmt.Errorf("invalid storage provider purpose")
		}
		if err := validateStoragePrefix(p.Settings.AllowedPrefix); err != nil {
			return err
		}
		seen[p.ID] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range providers {
		if _, exists := m.providerSnapshots[p.ID]; !exists {
			m.providerSnapshots[p.ID] = p
		}
	}
	return nil
}

func (m *Manager) loadUploadProvider(id string) (*Store, error) {
	m.reconfigureMu.Lock()
	defer m.reconfigureMu.Unlock()
	m.mu.RLock()
	cached := m.uploadStores[id]
	snapshot, known := m.providerSnapshots[id]
	m.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}
	if !known {
		return nil, fmt.Errorf("upload storage provider unavailable")
	}
	if snapshot.Purpose == "component-input" || snapshot.Purpose == "component-input-legacy" {
		store, err := m.inputStoreFor(snapshot.Settings)
		if err != nil {
			return nil, err
		}
		if store == nil {
			return nil, fmt.Errorf("historical input provider disabled")
		}
		if snapshot.Purpose == "component-input-legacy" {
			store.providerID = ""
		}
		if store.uploadProviderID() != id {
			return nil, fmt.Errorf("historical input provider identity mismatch")
		}
		m.mu.Lock()
		m.uploadStores[id] = store
		m.mu.Unlock()
		return store, nil
	}
	cfg, err := m.configFor(snapshot.Settings, true)
	if err != nil {
		return nil, err
	}
	if snapshot.Settings.Backend == "local" {
		cfg.DataDir = snapshot.DataDir
	}
	// Historical upload I/O must not create buckets, set retention, or depend on
	// the availability of unrelated component-source bindings/GitLab providers.
	cfg.AuditArchiveRetentionMode = ""
	cfg.AuditArchiveRetentionDays = 0
	cfg.AuditArchiveLegalHold = false
	cfg.ComponentSourceBindingsFile = ""
	cfg.GitLabProviderSecretRef, cfg.GitLabPackageToken, cfg.GitLabPackageBaseURL = "", "", ""
	cfg.GitLabRequireSecretRefs = false
	cfg.ComponentInputS3 = config.ComponentInputS3Config{MaxBytes: m.base.ComponentInputS3.MaxBytes, TimeoutSeconds: m.base.ComponentInputS3.TimeoutSeconds, MaxConcurrent: m.base.ComponentInputS3.MaxConcurrent, TempMaxBytes: m.base.ComponentInputS3.TempMaxBytes}
	store, err := newStore(cfg, m.resolve)
	if err != nil {
		return nil, err
	}
	if store.uploadProviderID() != id {
		return nil, fmt.Errorf("historical storage provider identity mismatch")
	}
	store.attachInputBudget(m.inputBudget)
	m.mu.Lock()
	m.uploadStores[id] = store
	m.mu.Unlock()
	return store, nil
}
