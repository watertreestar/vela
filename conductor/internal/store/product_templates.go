package store

import (
	"io"
	"io/fs"
	"os"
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
