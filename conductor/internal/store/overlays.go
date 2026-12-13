package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"vela/conductor/internal/apperr"
)

var (
	overlayProductIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	overlayNamePattern      = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func validateOverlayProductID(productID string) error {
	if strings.TrimSpace(productID) == "" ||
		strings.Contains(productID, "..") ||
		strings.ContainsAny(productID, `/\:`) ||
		strings.IndexFunc(productID, unicode.IsControl) >= 0 ||
		!overlayProductIDPattern.MatchString(productID) {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("invalid product id %q", productID)).
			WithField("id").
			WithParam("id", productID)
	}
	return nil
}

func validateOverlayKind(kind string) error {
	if kind != "profiles" && kind != "customers" {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("unsupported overlay kind %q", kind)).
			WithField("kind").
			WithParam("kind", kind)
	}
	return nil
}

func validateOverlayName(name string) error {
	if name == "" || name == "." || strings.Contains(name, "..") || !overlayNamePattern.MatchString(name) {
		return apperr.Validation("VALIDATION_INVALID_REQUEST", fmt.Sprintf("invalid overlay name %q", name)).
			WithField("name").
			WithParam("name", name)
	}
	return nil
}

func unmarshalOverlayMap(content []byte) (map[string]any, error) {
	var overlay map[string]any
	if err := json.Unmarshal(content, &overlay); err != nil {
		return nil, err
	}
	return overlay, nil
}

func listOverlayFiles(productsDir string, productID string, kind string) ([]OverlayRecord, error) {
	if err := validateOverlayProductID(productID); err != nil {
		return nil, err
	}
	if err := validateOverlayKind(kind); err != nil {
		return nil, err
	}
	productsRoot, err := os.OpenRoot(productsDir)
	if errors.Is(err, os.ErrNotExist) {
		return []OverlayRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer productsRoot.Close()

	dir, err := productsRoot.Open(filepath.Join(productID, kind))
	if errors.Is(err, os.ErrNotExist) {
		return []OverlayRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()

	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	records := []OverlayRecord{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		name := entry.Name()[:len(entry.Name())-len(".json")]
		if err := validateOverlayName(name); err != nil {
			return nil, err
		}
		content, err := productsRoot.ReadFile(filepath.Join(productID, kind, name+".json"))
		if err != nil {
			return nil, err
		}
		overlay, err := unmarshalOverlayMap(content)
		if err != nil {
			return nil, err
		}
		records = append(records, OverlayRecord{Name: name, Kind: kind, Data: overlay})
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Name < records[j].Name
	})
	return records, nil
}

func readOverlayFile(productsDir string, productID string, kind string, name string) (map[string]any, error) {
	if err := validateOverlayProductID(productID); err != nil {
		return nil, err
	}
	if err := validateOverlayKind(kind); err != nil {
		return nil, err
	}
	if err := validateOverlayName(name); err != nil {
		return nil, err
	}
	var lastErr error
	if productsRoot, err := os.OpenRoot(productsDir); err == nil {
		content, readErr := productsRoot.ReadFile(filepath.Join(productID, kind, name+".json"))
		_ = productsRoot.Close()
		if readErr == nil {
			return unmarshalOverlayMap(content)
		}
		lastErr = readErr
	} else {
		lastErr = err
	}

	parentDir := filepath.Dir(filepath.Clean(productsDir))
	if sharedRoot, err := os.OpenRoot(parentDir); err == nil {
		content, readErr := sharedRoot.ReadFile(filepath.Join(kind, name+".json"))
		_ = sharedRoot.Close()
		if readErr == nil {
			return unmarshalOverlayMap(content)
		}
		lastErr = readErr
	} else {
		lastErr = err
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, os.ErrNotExist
}

func writeOverlayFile(productsDir string, productID string, kind string, name string, raw json.RawMessage) (OverlayRecord, error) {
	if err := validateOverlayProductID(productID); err != nil {
		return OverlayRecord{}, err
	}
	if err := validateOverlayKind(kind); err != nil {
		return OverlayRecord{}, err
	}
	if err := validateOverlayName(name); err != nil {
		return OverlayRecord{}, err
	}
	overlay, err := unmarshalOverlayMap(raw)
	if err != nil {
		return OverlayRecord{}, err
	}
	content, err := json.MarshalIndent(overlay, "", "  ")
	if err != nil {
		return OverlayRecord{}, err
	}
	if err := os.MkdirAll(productsDir, 0o755); err != nil {
		return OverlayRecord{}, err
	}
	productsRoot, err := os.OpenRoot(productsDir)
	if err != nil {
		return OverlayRecord{}, err
	}
	defer productsRoot.Close()

	relDir := filepath.Join(productID, kind)
	if err := productsRoot.MkdirAll(relDir, 0o755); err != nil {
		return OverlayRecord{}, err
	}
	if err := productsRoot.WriteFile(filepath.Join(relDir, name+".json"), content, 0o644); err != nil {
		return OverlayRecord{}, err
	}
	return OverlayRecord{Name: name, Kind: kind, Data: overlay}, nil
}
