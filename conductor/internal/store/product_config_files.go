package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"vela/conductor/internal/apperr"
	"vela/conductor/internal/domain"
)

const ProductConfigFilesDDL = `
create table if not exists product_config_files (
  product_id text not null,
  scope text not null,
  scope_name text not null default '',
  path text not null,
  content text not null,
  render_template boolean not null default true,
  sha256 text not null,
  updated_by text not null default '',
  updated_at timestamptz not null,
  primary key (product_id, scope, scope_name, path)
);

create index if not exists product_config_files_product_idx on product_config_files(product_id, scope, scope_name);
`

type ProductConfigFileStore interface {
	ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error)
	GetProductConfigFile(productID string, scope string, scopeName string, path string) (domain.ProductConfigFile, error)
	SaveProductConfigFile(file domain.ProductConfigFile) (domain.ProductConfigFile, error)
	DeleteProductConfigFile(productID string, scope string, scopeName string, path string) error
	CloneProductConfigFiles(fromProductID string, toProductID string) error
}

func normalizeConfigFileRecord(file domain.ProductConfigFile) domain.ProductConfigFile {
	sum := sha256.Sum256([]byte(file.Content))
	file.SHA256 = hex.EncodeToString(sum[:])
	file.Origin = "managed"
	if file.Scope == domain.ConfigFileScopeDefault {
		file.ScopeName = ""
	}
	if file.UpdatedAt.IsZero() {
		file.UpdatedAt = time.Now().UTC()
	}
	return file
}

func sortConfigFiles(files []domain.ProductConfigFile) {
	scopeRank := map[string]int{
		domain.ConfigFileScopeDefault:  0,
		domain.ConfigFileScopeProfile:  1,
		domain.ConfigFileScopeCustomer: 2,
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].Path != files[j].Path {
			return files[i].Path < files[j].Path
		}
		if scopeRank[files[i].Scope] != scopeRank[files[j].Scope] {
			return scopeRank[files[i].Scope] < scopeRank[files[j].Scope]
		}
		return files[i].ScopeName < files[j].ScopeName
	})
}

func (s *JSONStore) configFilesFilePath() string {
	return filepath.Join(s.dataDir, "product_config_files.json")
}

func (s *JSONStore) readConfigFilesLocked() ([]domain.ProductConfigFile, error) {
	payload, err := os.ReadFile(s.configFilesFilePath())
	if errors.Is(err, os.ErrNotExist) {
		return []domain.ProductConfigFile{}, nil
	}
	if err != nil {
		return nil, err
	}
	var items []domain.ProductConfigFile
	if err := json.Unmarshal(payload, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *JSONStore) writeConfigFilesLocked(items []domain.ProductConfigFile) error {
	return writeJSONAtomic(s.configFilesFilePath(), items)
}

func (s *JSONStore) ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readConfigFilesLocked()
	if err != nil {
		return nil, err
	}
	result := make([]domain.ProductConfigFile, 0)
	for _, item := range items {
		if item.ProductID == productID {
			if item.Origin == "" {
				item.Origin = "managed"
			}
			result = append(result, item)
		}
	}
	sortConfigFiles(result)
	return result, nil
}

func (s *JSONStore) GetProductConfigFile(productID string, scope string, scopeName string, path string) (domain.ProductConfigFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scope == domain.ConfigFileScopeDefault {
		scopeName = ""
	}
	items, err := s.readConfigFilesLocked()
	if err != nil {
		return domain.ProductConfigFile{}, err
	}
	for _, item := range items {
		if item.ProductID == productID && item.Scope == scope && item.ScopeName == scopeName && item.Path == path {
			if item.Origin == "" {
				item.Origin = "managed"
			}
			return item, nil
		}
	}
	return domain.ProductConfigFile{}, apperr.NotFound("RESOURCE_NOT_FOUND", "config file not found")
}

func (s *JSONStore) SaveProductConfigFile(file domain.ProductConfigFile) (domain.ProductConfigFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file = normalizeConfigFileRecord(file)
	items, err := s.readConfigFilesLocked()
	if err != nil {
		return domain.ProductConfigFile{}, err
	}
	updated := false
	for i := range items {
		if items[i].ProductID == file.ProductID && items[i].Scope == file.Scope && items[i].ScopeName == file.ScopeName && items[i].Path == file.Path {
			items[i] = file
			updated = true
			break
		}
	}
	if !updated {
		items = append(items, file)
	}
	if err := s.writeConfigFilesLocked(items); err != nil {
		return domain.ProductConfigFile{}, err
	}
	return file, nil
}

func (s *JSONStore) DeleteProductConfigFile(productID string, scope string, scopeName string, path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scope == domain.ConfigFileScopeDefault {
		scopeName = ""
	}
	items, err := s.readConfigFilesLocked()
	if err != nil {
		return err
	}
	next := make([]domain.ProductConfigFile, 0, len(items))
	found := false
	for _, item := range items {
		if item.ProductID == productID && item.Scope == scope && item.ScopeName == scopeName && item.Path == path {
			found = true
			continue
		}
		next = append(next, item)
	}
	if !found {
		return apperr.NotFound("RESOURCE_NOT_FOUND", "config file not found")
	}
	return s.writeConfigFilesLocked(next)
}

func (s *JSONStore) CloneProductConfigFiles(fromProductID string, toProductID string) error {
	if strings.TrimSpace(fromProductID) == "" || strings.TrimSpace(toProductID) == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.readConfigFilesLocked()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	clones := make([]domain.ProductConfigFile, 0)
	for _, item := range items {
		if item.ProductID == fromProductID {
			cloned := item
			cloned.ProductID = toProductID
			cloned.UpdatedAt = now
			clones = append(clones, cloned)
		}
	}
	if len(clones) == 0 {
		return nil
	}
	items = append(items, clones...)
	return s.writeConfigFilesLocked(items)
}

func (s *PostgresStore) ListProductConfigFiles(productID string) ([]domain.ProductConfigFile, error) {
	rows, err := s.db.Query(`
		select product_id, scope, scope_name, path, content, render_template, sha256, updated_by, updated_at
		from product_config_files
		where product_id = $1
		order by path asc, scope asc, scope_name asc
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.ProductConfigFile, 0)
	for rows.Next() {
		var item domain.ProductConfigFile
		if err := rows.Scan(&item.ProductID, &item.Scope, &item.ScopeName, &item.Path, &item.Content, &item.RenderTemplate, &item.SHA256, &item.UpdatedBy, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.Origin = "managed"
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sortConfigFiles(result)
	return result, nil
}

func (s *PostgresStore) GetProductConfigFile(productID string, scope string, scopeName string, path string) (domain.ProductConfigFile, error) {
	if scope == domain.ConfigFileScopeDefault {
		scopeName = ""
	}
	var item domain.ProductConfigFile
	err := s.db.QueryRow(`
		select product_id, scope, scope_name, path, content, render_template, sha256, updated_by, updated_at
		from product_config_files
		where product_id = $1 and scope = $2 and scope_name = $3 and path = $4
	`, productID, scope, scopeName, path).Scan(&item.ProductID, &item.Scope, &item.ScopeName, &item.Path, &item.Content, &item.RenderTemplate, &item.SHA256, &item.UpdatedBy, &item.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductConfigFile{}, apperr.NotFound("RESOURCE_NOT_FOUND", "config file not found")
	}
	if err != nil {
		return domain.ProductConfigFile{}, err
	}
	item.Origin = "managed"
	return item, nil
}

func (s *PostgresStore) SaveProductConfigFile(file domain.ProductConfigFile) (domain.ProductConfigFile, error) {
	file = normalizeConfigFileRecord(file)
	_, err := s.db.Exec(`
		insert into product_config_files (product_id, scope, scope_name, path, content, render_template, sha256, updated_by, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		on conflict (product_id, scope, scope_name, path) do update set
			content = excluded.content,
			render_template = excluded.render_template,
			sha256 = excluded.sha256,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at
	`, file.ProductID, file.Scope, file.ScopeName, file.Path, file.Content, file.RenderTemplate, file.SHA256, file.UpdatedBy, file.UpdatedAt)
	if err != nil {
		return domain.ProductConfigFile{}, err
	}
	return file, nil
}

func (s *PostgresStore) DeleteProductConfigFile(productID string, scope string, scopeName string, path string) error {
	if scope == domain.ConfigFileScopeDefault {
		scopeName = ""
	}
	res, err := s.db.Exec(`
		delete from product_config_files
		where product_id = $1 and scope = $2 and scope_name = $3 and path = $4
	`, productID, scope, scopeName, path)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return apperr.NotFound("RESOURCE_NOT_FOUND", "config file not found")
	}
	return nil
}

func (s *PostgresStore) CloneProductConfigFiles(fromProductID string, toProductID string) error {
	if strings.TrimSpace(fromProductID) == "" || strings.TrimSpace(toProductID) == "" {
		return nil
	}
	_, err := s.db.Exec(`
		insert into product_config_files (product_id, scope, scope_name, path, content, render_template, sha256, updated_by, updated_at)
		select $2, scope, scope_name, path, content, render_template, sha256, updated_by, $3
		from product_config_files
		where product_id = $1
		on conflict (product_id, scope, scope_name, path) do nothing
	`, fromProductID, toProductID, time.Now().UTC())
	return err
}
