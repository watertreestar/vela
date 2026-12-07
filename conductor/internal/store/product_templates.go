package store

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"vela/conductor/internal/apperr"
)

const maxProductTemplateBytes = 1 << 20

func (s *JSONStore) ReadProductTemplate(productID string, name string) (string, error) {
	return readProductTemplate(s.productsDir, productID, name)
}

func (s *PostgresStore) ReadProductTemplate(productID string, name string) (string, error) {
	return readProductTemplate(s.productsDir, productID, name)
}

func (s *JSONStore) CloneProductTemplates(fromProductID string, toProductID string, templatePaths []string) error {
	return cloneProductTemplates(s.productsDir, fromProductID, toProductID, templatePaths)
}

func (s *PostgresStore) CloneProductTemplates(fromProductID string, toProductID string, templatePaths []string) error {
	return cloneProductTemplates(s.productsDir, fromProductID, toProductID, templatePaths)
}

func cloneProductTemplates(productsDir string, fromProductID string, toProductID string, templatePaths []string) error {
	if strings.TrimSpace(productsDir) == "" || len(templatePaths) == 0 {
		return nil
	}
	if !validTemplatePath(fromProductID) || strings.Contains(fromProductID, "/") || !validTemplatePath(toProductID) || strings.Contains(toProductID, "/") {
		return apperr.Validation("MANIFEST_TEMPLATE_INVALID", "invalid product id for template cloning")
	}
	for _, tpl := range templatePaths {
		if !validTemplatePath(tpl) {
			return apperr.Validation("MANIFEST_TEMPLATE_INVALID", "invalid template path")
		}
		content, err := readProductTemplate(productsDir, fromProductID, tpl)
		if err != nil {
			return err
		}
		dest := filepath.Join(productsDir, toProductID, filepath.FromSlash(tpl))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func readProductTemplate(productsDir string, productID string, name string) (string, error) {
	invalid := func() error {
		return apperr.Validation("MANIFEST_TEMPLATE_INVALID", "template must be a UTF-8 file of at most 1 MiB within its product directory")
	}
	if !validTemplatePath(productID) || strings.Contains(productID, "/") || !validTemplatePath(name) {
		return "", invalid()
	}
	products, err := os.OpenRoot(productsDir)
	if err != nil {
		return "", invalid()
	}
	defer products.Close()
	product, err := products.OpenRoot(productID)
	if err != nil {
		return "", invalid()
	}
	defer product.Close()
	file, err := product.Open(name)
	if err != nil {
		return "", invalid()
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxProductTemplateBytes {
		return "", invalid()
	}
	content, err := io.ReadAll(io.LimitReader(file, maxProductTemplateBytes+1))
	if err != nil || len(content) > maxProductTemplateBytes || !utf8.Valid(content) {
		return "", invalid()
	}
	return string(content), nil
}

func validTemplatePath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:") && strings.IndexFunc(name, unicode.IsControl) < 0
}
