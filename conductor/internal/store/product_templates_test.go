package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProductTemplateSnapshotBoundaries(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "demo", "linux"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "demo", "linux", "compose.yml")
	original := "services:\n  api:\n    image: app:{{version}}\n"
	if err := os.WriteFile(file, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	content, err := readProductTemplate(root, "demo", "linux/compose.yml")
	if err != nil || content != original {
		t.Fatalf("template snapshot: %q %v", content, err)
	}
	for _, path := range []string{"../outside", "/absolute", "linux\\compose.yml", "C:relative", "linux/../compose.yml", "linux/\nfile", "missing", "."} {
		if _, err := readProductTemplate(root, "demo", path); err == nil {
			t.Errorf("accepted invalid template path %q", path)
		}
	}
	if _, err := readProductTemplate(root, "../demo", "linux/compose.yml"); err == nil {
		t.Fatal("accepted product traversal")
	}
	for _, content := range [][]byte{{0xff, 0xfe}, []byte(strings.Repeat("x", maxProductTemplateBytes+1))} {
		if err := os.WriteFile(file, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readProductTemplate(root, "demo", "linux/compose.yml"); err == nil {
			t.Fatal("accepted invalid UTF-8 or oversized template")
		}
	}
}

func TestProductTemplateRejectsEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("not a product template"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "demo", "escape")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := readProductTemplate(root, "demo", "escape"); err == nil {
		t.Fatal("read template outside product root")
	}
}
