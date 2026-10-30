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
	store, err := m.loadUploadProvider(providerID)
	if err != nil {
		return domain.UploadRecord{}, err
	}
	return store.SaveUpload(file, header)
}

// Retained stores permit in-process reconfiguration without redirecting history.
// After restart restored metadata loads lazily; unknown locations fail closed.
func (m *Manager) storeForUpload(record domain.UploadRecord) (*Store, error) {
	if record.Location == nil {
		return nil, fmt.Errorf("legacy upload requires explicit location migration")
	}
	return m.loadUploadProvider(record.Location.ProviderID)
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
