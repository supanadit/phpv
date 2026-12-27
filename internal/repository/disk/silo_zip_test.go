package disk

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func writeZipArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSiloRepository_Extract_Zip(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "php-8.4.5.zip")
	data := writeZipArchive(t, map[string]string{
		"php.exe":          "binary",
		"ext/php_curl.dll": "dll",
		"../escape.txt":    "should-be-skipped",
	})
	if err := os.WriteFile(archivePath, data, 0o644); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(dir, "out")
	repo := NewSiloRepository()

	extracted, err := repo.Extract(context.Background(), archivePath, destDir)
	if err != nil {
		t.Fatalf("Extract returned error: %v", err)
	}
	if !extracted {
		t.Fatalf("expected extracted=true")
	}

	if got, err := os.ReadFile(filepath.Join(destDir, "php.exe")); err != nil || string(got) != "binary" {
		t.Fatalf("php.exe = %q, err=%v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(destDir, "ext", "php_curl.dll")); err != nil || string(got) != "dll" {
		t.Fatalf("ext/php_curl.dll = %q, err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("path traversal file should not exist")
	}

	// Re-extracting to non-empty destDir should skip.
	extracted2, err := repo.Extract(context.Background(), archivePath, destDir)
	if err != nil {
		t.Fatalf("second Extract returned error: %v", err)
	}
	if extracted2 {
		t.Fatalf("expected extracted=false on second call")
	}
}
