package artifact

import (
	"fmt"
	"mime/multipart"
	"net/http"
	"vela/conductor/internal/domain"
)

func (m *Manager) OutputProviderID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.current.uploadProviderID()
}

func (m *Manager) SaveUploadToProvider(providerID string, file multipart.File, header *multipart.FileHeader) (domain.UploadRecord, error) {
	m.mu.RLock()
	store := m.uploadStores[providerID]
	m.mu.RUnlock()
	if store == nil {
		return domain.UploadRecord{}, fmt.Errorf("output storage provider unavailable")
	}
	return store.SaveUpload(file, header)
}

// Retained stores permit in-process reconfiguration without redirecting history.
// After restart unknown locations fail closed; they are never guessed from URI.
func (m *Manager) storeForUpload(record domain.UploadRecord) (*Store, error) {
	if record.Location == nil {
		return nil, fmt.Errorf("legacy upload requires explicit location migration")
	}
	m.mu.RLock()
	store := m.uploadStores[record.Location.ProviderID]
	m.mu.RUnlock()
	if store == nil {
		return nil, fmt.Errorf("upload storage provider unavailable")
	}
	return store, nil
}
func (m *Manager) ReadUploadRecord(record domain.UploadRecord) ([]byte, error) {
	store, err := m.storeForUpload(record)
	if err != nil {
		return nil, err
	}
	return store.ReadUploadRecord(record)
}
func (m *Manager) DeleteUploadRecord(record domain.UploadRecord) error {
	store, err := m.storeForUpload(record)
	if err != nil {
		return err
	}
	return store.DeleteUploadRecord(record)
}
func (m *Manager) ServeUploadRecord(w http.ResponseWriter, r *http.Request, record domain.UploadRecord) error {
	store, err := m.storeForUpload(record)
	if err != nil {
		return err
	}
	return store.ServeUploadRecord(w, r, record)
}
