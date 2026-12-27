package replace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDir_ExistingDirSuccessRemovesBackup(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "pkg")
	writeFile(t, filepath.Join(prefix, "version.txt"), "old")

	err := Dir(prefix, func() error {
		writeFile(t, filepath.Join(prefix, "version.txt"), "new")
		return nil
	})
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if got := readFile(t, filepath.Join(prefix, "version.txt")); got != "new" {
		t.Fatalf("version.txt = %q, want new", got)
	}
	if _, err := os.Stat(prefix + ".bak"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("backup should be removed on success, statErr = %v", err)
	}
}

func TestDir_ExistingDirBuildFailureRestoresOld(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "pkg")
	writeFile(t, filepath.Join(prefix, "version.txt"), "old")

	boom := errors.New("build failed")
	err := Dir(prefix, func() error {
		writeFile(t, filepath.Join(prefix, "version.txt"), "partial")
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Dir error = %v, want %v", err, boom)
	}
	if got := readFile(t, filepath.Join(prefix, "version.txt")); got != "old" {
		t.Fatalf("version.txt = %q, want old", got)
	}
	if _, err := os.Stat(prefix + ".bak"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("backup should be gone after restore, statErr = %v", err)
	}
}

func TestDir_NoExistingDirBuildFailureLeavesNoPrefix(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "pkg")

	err := Dir(prefix, func() error {
		writeFile(t, filepath.Join(prefix, "version.txt"), "partial")
		return errors.New("build failed")
	})
	if err == nil {
		t.Fatal("Dir expected error")
	}
	if _, err := os.Stat(prefix); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("partial prefix should be removed, statErr = %v", err)
	}
}
