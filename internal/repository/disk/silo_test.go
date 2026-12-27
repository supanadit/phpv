package disk

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/supanadit/phpv/internal/paths"
)

func newTestServer(content string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, content)
	}))
}

func sha256Hex(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

func urlHashPrefix(url string) string {
	h := sha256.Sum256([]byte(url))
	return hex.EncodeToString(h[:6])
}

func TestSiloRepository_Download_NoChecksum(t *testing.T) {
	server := newTestServer("hello world")
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	if _, err := repo.Download(context.Background(), server.URL+"/package.tar.gz", "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "package.tar.gz"))
	if err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("downloaded content = %q, want %q", got, "hello world")
	}
}

func TestSiloRepository_Download_WithValidChecksum(t *testing.T) {
	content := "checksum-verified-content"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	want := sha256Hex(content)
	if _, err := repo.Download(context.Background(), server.URL+"/file.tar.gz", "sha256", want); err != nil {
		t.Fatalf("Download with valid checksum returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "file.tar.gz"))
	if err != nil {
		t.Fatalf("ReadFile error: %v", err)
	}
	if string(got) != content {
		t.Fatalf("downloaded content = %q, want %q", got, content)
	}
}

func TestSiloRepository_Download_WithInvalidChecksum(t *testing.T) {
	content := "some content"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	_, err := repo.Download(context.Background(), server.URL+"/bad.tar.gz", "sha256", "deadbeef")
	if err == nil {
		t.Fatal("Download with invalid checksum expected error, got nil")
	}

	// The temp .part file should have been cleaned up and the final file
	// should not exist.
	if _, statErr := os.Stat(filepath.Join(dir, "bad.tar.gz")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("final file should not exist after checksum mismatch, statErr = %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "bad.tar.gz.part")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("temp .part file should not exist after checksum mismatch, statErr = %v", statErr)
	}
}

func TestSiloRepository_Download_HTTLError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	if _, err := repo.Download(context.Background(), server.URL+"/missing.tar.gz", "", ""); err == nil {
		t.Fatal("Download with 404 status expected error, got nil")
	}
}

func TestSiloRepository_Download_CreatesBaseDir(t *testing.T) {
	content := "nested dir test"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	nested := filepath.Join(dir, "a", "b", "c")
	repo := NewSiloRepository()
	repo.baseDir = nested

	if _, err := repo.Download(context.Background(), server.URL+"/nested.tar.gz", "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	if _, err := os.Stat(nested); err != nil {
		t.Fatalf("base directory was not created: %v", err)
	}
}

func TestSiloRepository_Download_UnsupportedChecksum(t *testing.T) {
	content := "content"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	if _, err := repo.Download(context.Background(), server.URL+"/file.tar.gz", "md5", "abc"); err == nil {
		t.Fatal("Download with unsupported checksum type expected error, got nil")
	}
}

func TestNewSiloRepository_UsesPHPVRoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	want := filepath.Join(dir, "caches")
	if repo.baseDir != want {
		t.Fatalf("repo.baseDir = %q, want %q", repo.baseDir, want)
	}
}

func TestSiloRepository_Download_SkipExisting(t *testing.T) {
	content := "already downloaded"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	// Pre-create the file with content.
	target := filepath.Join(dir, "package.tar.gz")
	if err := os.WriteFile(target, []byte(content), 0644); err != nil {
		t.Fatalf("pre-create file: %v", err)
	}

	// Download should skip — server should not be hit.
	// Use a server that returns a different body to prove skip.
	server2 := newTestServer("different content")
	defer server2.Close()

	if _, err := repo.Download(context.Background(), server2.URL+"/package.tar.gz", "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	// File should still have original content.
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != content {
		t.Fatalf("file overwritten, content = %q, want %q", got, content)
	}
}

func TestSiloRepository_Download_SkipEmptyFileRedownloads(t *testing.T) {
	content := "fresh download"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	// Pre-create a zero-byte file — should NOT be skipped.
	target := filepath.Join(dir, "package.tar.gz")
	if err := os.WriteFile(target, []byte{}, 0644); err != nil {
		t.Fatalf("pre-create empty file: %v", err)
	}

	if _, err := repo.Download(context.Background(), server.URL+"/package.tar.gz", "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != content {
		t.Fatalf("empty file not re-downloaded, content = %q, want %q", got, content)
	}
}

func TestSiloRepository_Download_StalePartFileRemoved(t *testing.T) {
	content := "clean download"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	url := server.URL + "/package.tar.gz"
	part := filepath.Join(dir, "package.tar.gz."+urlHashPrefix(url)+".part")

	// Simulate a stale .part file from a previous interrupted run.
	if err := os.WriteFile(part, []byte("incomplete"), 0644); err != nil {
		t.Fatalf("create stale .part: %v", err)
	}

	if _, err := repo.Download(context.Background(), url, "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	// Stale .part should be gone.
	if _, err := os.Stat(part); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale .part file should be removed, statErr = %v", err)
	}

	// Final file should have correct content.
	got, err := os.ReadFile(filepath.Join(dir, "package.tar.gz"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != content {
		t.Fatalf("content = %q, want %q", got, content)
	}
}

func TestSiloRepository_Download_NoPartFileOnSuccess(t *testing.T) {
	content := "success"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	url := server.URL + "/package.tar.gz"
	if _, err := repo.Download(context.Background(), url, "", ""); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	part := filepath.Join(dir, "package.tar.gz."+urlHashPrefix(url)+".part")
	if _, err := os.Stat(part); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf(".part file should not exist after successful download")
	}
}

// writeTarGz authors a .tar.gz containing the given files and returns the
// archive bytes.
func writeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	mtime := time.Unix(1700000000, 0)
	for name, content := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), ModTime: mtime}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// TestSiloRepository_Extract_TruncatedGzipRejected verifies that a .tar.gz
// whose gzip footer (CRC32/size) is missing is rejected instead of being
// renamed into place with a partial last file. This is the crash-truncation
// case: the tar stream ends cleanly (end-of-archive blocks present) but the
// gzip trailer is gone, so only gz.Close() can detect the corruption.
func TestSiloRepository_Extract_TruncatedGzipRejected(t *testing.T) {
	archive := writeTarGz(t, map[string]string{"data_file.c": "full content"})

	// Drop the 8-byte gzip trailer (CRC32 + ISIZE).
	truncated := archive[:len(archive)-8]

	archivePath := filepath.Join(t.TempDir(), "pkg.tar.gz")
	if err := os.WriteFile(archivePath, truncated, 0o644); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(t.TempDir(), "pkg")
	repo := NewSiloRepository()
	if _, err := repo.Extract(context.Background(), archivePath, destDir); err == nil {
		t.Fatal("Extract of truncated .tar.gz expected error, got nil")
	}

	// The destination must not exist — a partial tree must never be committed.
	if _, err := os.Stat(destDir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("destDir should not exist after truncated extraction, statErr = %v", err)
	}
}

// TestSiloRepository_Download_TruncatedContentLength verifies that a download
// whose body is shorter than the advertised Content-Length is rejected and no
// final file is committed.
func TestSiloRepository_Download_TruncatedContentLength(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Advertise 100 bytes but send only 5, then close.
		io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nhello")
	}()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	url := "http://" + ln.Addr().String() + "/pkg.tar.gz"
	if _, err := repo.Download(context.Background(), url, "", ""); err == nil {
		t.Fatal("Download of truncated body expected error, got nil")
	}

	if _, err := os.Stat(filepath.Join(dir, "pkg.tar.gz")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("final file should not exist after truncated download, statErr = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pkg.tar.gz.part")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf(".part file should not exist after truncated download, statErr = %v", err)
	}
}

// TestSiloRepository_Download_CorruptCachedFileRedownloads verifies that an
// existing cached file that fails its checksum is removed and re-downloaded
// rather than silently trusted.
func TestSiloRepository_Download_CorruptCachedFileRedownloads(t *testing.T) {
	content := "good content"
	server := newTestServer(content)
	defer server.Close()

	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	// Pre-create a corrupt cached file that does NOT match the checksum.
	target := filepath.Join(dir, "pkg.tar.gz")
	if err := os.WriteFile(target, []byte("corrupt bytes"), 0644); err != nil {
		t.Fatalf("pre-create corrupt file: %v", err)
	}

	want := sha256Hex(content)
	if _, err := repo.Download(context.Background(), server.URL+"/pkg.tar.gz", "sha256", want); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != content {
		t.Fatalf("corrupt cached file not re-downloaded, content = %q, want %q", got, content)
	}
}

// TestSiloRepository_Download_ValidCachedFileSkipped verifies that an existing
// cached file that matches its checksum is skipped (server not hit).
func TestSiloRepository_Download_ValidCachedFileSkipped(t *testing.T) {
	content := "already good"
	dir := t.TempDir()
	repo := NewSiloRepository()
	repo.baseDir = dir

	target := filepath.Join(dir, "pkg.tar.gz")
	if err := os.WriteFile(target, []byte(content), 0644); err != nil {
		t.Fatalf("pre-create file: %v", err)
	}

	// Server returns different content; if the cached file is trusted it is
	// never fetched and the original content is preserved.
	server := newTestServer("different content")
	defer server.Close()

	want := sha256Hex(content)
	if _, err := repo.Download(context.Background(), server.URL+"/pkg.tar.gz", "sha256", want); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != content {
		t.Fatalf("valid cached file was overwritten, content = %q, want %q", got, content)
	}
}

func TestSiloRepository_Extract_PreservesMtime(t *testing.T) {
	// Author a .tar.gz that mirrors a PHP release tarball: a shipped generated
	// source (.c) listed before its generator (.re), both with an identical
	// mtime. If extraction preserved mtimes, the files stay equal so make does
	// not regenerate the .c from the .re.
	archivePath := filepath.Join(t.TempDir(), "pkg.tar.gz")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	mtime := time.Unix(1700000000, 0)
	for _, name := range []string{"src/something.c", "src/something.re"} {
		hdr := &tar.Header{
			Name:    name,
			Mode:    0o644,
			Size:    5,
			ModTime: mtime,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(t.TempDir(), "pkg")
	repo := NewSiloRepository()
	if _, err := repo.Extract(context.Background(), archivePath, destDir); err != nil {
		t.Fatalf("Extract returned error: %v", err)
	}

	for _, name := range []string{"src/something.c", "src/something.re"} {
		fi, err := os.Stat(filepath.Join(destDir, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if !fi.ModTime().Equal(mtime) {
			t.Fatalf("%s mtime = %v, want %v (mtime not preserved from archive)", name, fi.ModTime(), mtime)
		}
	}
}

func TestSiloRepository_ExtractXz_TempFile(t *testing.T) {
	if _, err := exec.LookPath("xz"); err != nil {
		t.Skip("xz binary not available")
	}

	// Author a .tar.xz: a tar stream with two files, compressed via xz.
	var tarBuf bytes.Buffer
	tw := tar.NewWriter(&tarBuf)
	mtime := time.Unix(1700000000, 0)
	for _, name := range []string{"a.txt", "sub/b.txt"} {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: 5, ModTime: mtime}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}

	archivePath := filepath.Join(t.TempDir(), "pkg.tar.xz")
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = bytes.NewReader(tarBuf.Bytes())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("xz compress: %v", err)
	}
	if err := os.WriteFile(archivePath, out, 0o644); err != nil {
		t.Fatal(err)
	}

	destDir := filepath.Join(t.TempDir(), "pkg")
	repo := NewSiloRepository()
	if _, err := repo.Extract(context.Background(), archivePath, destDir); err != nil {
		t.Fatalf("Extract (.tar.xz) returned error: %v", err)
	}

	for _, name := range []string{"a.txt", "sub/b.txt"} {
		fi, err := os.Stat(filepath.Join(destDir, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if !fi.ModTime().Equal(mtime) {
			t.Fatalf("%s mtime = %v, want %v (mtime not preserved)", name, fi.ModTime(), mtime)
		}
	}
}

func TestSiloRepository_GetState_None(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	state, err := repo.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState returned error: %v", err)
	}
	if state != "" {
		t.Fatalf("GetState = %q, want empty", state)
	}
}

func TestSiloRepository_MarkInProgress(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.MarkInProgress("php", "8.4.0"); err != nil {
		t.Fatalf("MarkInProgress returned error: %v", err)
	}

	state, err := repo.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState returned error: %v", err)
	}
	if state != "in_progress" {
		t.Fatalf("GetState = %q, want in_progress", state)
	}
}

func TestSiloRepository_MarkComplete(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.MarkInProgress("php", "8.4.0"); err != nil {
		t.Fatalf("MarkInProgress returned error: %v", err)
	}
	if err := repo.MarkComplete("php", "8.4.0"); err != nil {
		t.Fatalf("MarkComplete returned error: %v", err)
	}

	state, err := repo.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState returned error: %v", err)
	}
	if state != "installed" {
		t.Fatalf("GetState = %q, want installed", state)
	}
}

func TestSiloRepository_MarkFailed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.MarkInProgress("php", "8.4.0"); err != nil {
		t.Fatalf("MarkInProgress returned error: %v", err)
	}
	if err := repo.MarkFailed("php", "8.4.0"); err != nil {
		t.Fatalf("MarkFailed returned error: %v", err)
	}

	state, err := repo.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState returned error: %v", err)
	}
	if state != "failed" {
		t.Fatalf("GetState = %q, want failed", state)
	}
}

func TestSiloRepository_GetDefault_None(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	ver, err := repo.GetDefault()
	if err != nil {
		t.Fatalf("GetDefault returned error: %v", err)
	}
	if ver != "" {
		t.Fatalf("GetDefault = %q, want empty", ver)
	}
}

func TestSiloRepository_SetDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.SetDefault("8.4.0"); err != nil {
		t.Fatalf("SetDefault returned error: %v", err)
	}

	ver, err := repo.GetDefault()
	if err != nil {
		t.Fatalf("GetDefault returned error: %v", err)
	}
	if ver != "8.4.0" {
		t.Fatalf("GetDefault = %q, want 8.4.0", ver)
	}
}

func TestSiloRepository_GetSilo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	silo := repo.GetSilo()
	if silo.Root != dir {
		t.Fatalf("GetSilo().Root = %q, want %q", silo.Root, dir)
	}
}

func TestSiloRepository_PathHelpers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()

	got := repo.PHPOutputPath("8.4.0")
	want := filepath.Join(dir, "packages", "php", "8.4.0")
	if got != want {
		t.Fatalf("PHPOutputPath = %q, want %q", got, want)
	}

	got = repo.SourcePath("php", "8.4.0")
	want = filepath.Join(dir, "sources", "php", "8.4.0")
	if got != want {
		t.Fatalf("SourcePath = %q, want %q", got, want)
	}

	got = repo.PackagePrefix("openssl", "1.1.1w")
	want = filepath.Join(dir, "packages", "openssl", "1.1.1w")
	if got != want {
		t.Fatalf("PackagePrefix = %q, want %q", got, want)
	}
}

func TestSiloRepository_StateFilePersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()

	// Write state via one instance.
	if err := repo.MarkInProgress("php", "8.4.0"); err != nil {
		t.Fatalf("MarkInProgress: %v", err)
	}
	if err := repo.MarkComplete("php", "8.4.0"); err != nil {
		t.Fatalf("MarkComplete: %v", err)
	}

	// Read state via a new instance (proves file persistence).
	repo2 := NewSiloRepository()
	state, err := repo2.GetState("php", "8.4.0")
	if err != nil {
		t.Fatalf("GetState: %v", err)
	}
	if state != "installed" {
		t.Fatalf("GetState = %q, want installed", state)
	}
}

func TestSiloRepository_DefaultFilePersistence(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.SetDefault("8.4.0"); err != nil {
		t.Fatalf("SetDefault: %v", err)
	}

	repo2 := NewSiloRepository()
	ver, err := repo2.GetDefault()
	if err != nil {
		t.Fatalf("GetDefault: %v", err)
	}
	if ver != "8.4.0" {
		t.Fatalf("GetDefault = %q, want 8.4.0", ver)
	}
}

func TestSiloPaths_WithPHPVRoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	if got := paths.RootPath(); got != dir {
		t.Fatalf("RootPath = %q, want %q", got, dir)
	}
	if got := paths.CachePath(); got != filepath.Join(dir, "caches") {
		t.Fatalf("CachePath = %q, want %q", got, filepath.Join(dir, "caches"))
	}
	if got := paths.SourcesPath(); got != filepath.Join(dir, "sources") {
		t.Fatalf("SourcesPath = %q, want %q", got, filepath.Join(dir, "sources"))
	}
	if got := paths.SourcePath("php", "8.4.0"); got != filepath.Join(dir, "sources", "php", "8.4.0") {
		t.Fatalf("SourcePath = %q, want %q", got, filepath.Join(dir, "sources", "php", "8.4.0"))
	}
	if got := paths.VersionPath("8.4.0"); got != filepath.Join(dir, "versions", "8.4.0") {
		t.Fatalf("VersionPath = %q, want %q", got, filepath.Join(dir, "versions", "8.4.0"))
	}
	if got := paths.PHPOutputPath("8.4.0"); got != filepath.Join(dir, "packages", "php", "8.4.0") {
		t.Fatalf("PHPOutputPath = %q, want %q", got, filepath.Join(dir, "packages", "php", "8.4.0"))
	}
	if got := paths.PackagePrefix("openssl", "1.1.1w"); got != filepath.Join(dir, "packages", "openssl", "1.1.1w") {
		t.Fatalf("PackagePrefix = %q, want %q", got, filepath.Join(dir, "packages", "openssl", "1.1.1w"))
	}
	if got := paths.BinPath(); got != filepath.Join(dir, "bin") {
		t.Fatalf("BinPath = %q, want %q", got, filepath.Join(dir, "bin"))
	}
	if got := paths.PackageStatePath("php", "8.4.0"); got != filepath.Join(dir, "packages", "php", "8.4.0", ".state") {
		t.Fatalf("PackageStatePath = %q, want %q", got, filepath.Join(dir, "packages", "php", "8.4.0", ".state"))
	}
	if got := paths.DefaultPath(); got != filepath.Join(dir, "default") {
		t.Fatalf("DefaultPath = %q, want %q", got, filepath.Join(dir, "default"))
	}
}

func TestSiloPaths_WithoutPHPVRoot(t *testing.T) {
	t.Setenv("PHPV_ROOT", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	expected := filepath.Join(home, ".phpv")
	if got := paths.RootPath(); got != expected {
		t.Fatalf("RootPath = %q, want %q", got, expected)
	}
}

func TestSiloPaths_StatePathCreatesDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PHPV_ROOT", dir)

	repo := NewSiloRepository()
	if err := repo.MarkInProgress("php", "8.4.0"); err != nil {
		t.Fatalf("MarkInProgress: %v", err)
	}

	stateFile := paths.PackageStatePath("php", "8.4.0")
	if _, err := os.Stat(stateFile); errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("state file %s should exist", stateFile)
	}
}
