package disk

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/supanadit/phpv/internal/archive"
)

// repoPatchesDir is the publication tree shipped in this repository.
func repoPatchesDir(t *testing.T) string {
	t.Helper()
	for _, c := range []string{"../../patches", "../../../patches"} {
		if _, err := os.Stat(filepath.Join(c, "zlib")); err == nil {
			abs, err := filepath.Abs(c)
			if err != nil {
				t.Fatal(err)
			}
			return abs
		}
	}
	t.Fatal("patches/ tree not found relative to test")
	return ""
}

// fetchSourceTarball downloads a release tarball into a temp dir, extracts it,
// and returns the extracted top-level source directory. required controls
// whether a fetch failure is fatal or skips the test.
func fetchSourceTarball(t *testing.T, url, topDir string, required bool) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping network-dependent patch test in -short mode")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if _, err := archive.Download(ctx, &http.Client{Timeout: time.Minute}, dir, url, "", ""); err != nil {
		if required {
			t.Fatalf("fetch %s: %v", url, err)
		}
		t.Skipf("cannot fetch %s: %v", url, err)
	}
	f, err := os.Open(filepath.Join(dir, filepath.Base(url)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := archive.ExtractTar(tar.NewReader(gz), srcDir); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(srcDir, topDir)
}

// Regression: compatibility patches must be selected for exactly the
// versions whose generated sources they fit. An over-broad range makes
// `patch` fail the whole build (PHP 5.0/5.1 once received the 5.6 curl
// configure hunk); an under-broad one leaves old toolchains broken.
func TestLegacyPatchRanges(t *testing.T) {
	repo := NewPatchRepository(repoPatchesDir(t), "", WithGOOS("linux"))

	cases := []struct {
		pkg, version, want string
	}{
		{"php", "4.0.6", "0001-drop-traditional-cpp"},
		{"php", "4.1.2", "0001-drop-traditional-cpp"},
		{"php", "4.1.2", "0001-legacy-libtool-objext"},
		{"php", "4.2.3", "0001-legacy-libtool-objext"},
		{"php", "4.3.11", "0001-legacy-arm64-compat"},
		{"php", "4.4.9", "0001-legacy-arm64-compat"},
		{"php", "5.2.17", "0001-configure-curl-cflags"},
		{"php", "5.0.5", "0001-openssl-lhash-compat"},
		{"php", "5.1.6", "0001-openssl-lhash-compat"},
		{"php", "5.6.40", "0001-configure-curl-cflags"},
		{"icu", "58.2", "0001-gcc15-compat"},
	}
	for _, tc := range cases {
		found := false
		for _, p := range repo.PatchesFor(tc.pkg, tc.version) {
			if p.Name == tc.want {
				found = true
			}
		}
		if !found {
			t.Errorf("%s@%s did not select %s", tc.pkg, tc.version, tc.want)
		}
	}

	// The OpenSSL 1.0.1u arm64 Configure target is darwin-only. It must be
	// selected on macOS and filtered out everywhere else via flags.yaml
	// `platforms`, not applied blindly on Linux.
	darwinRepo := NewPatchRepository(repoPatchesDir(t), "", WithGOOS("darwin"))
	darwinFound := false
	for _, p := range darwinRepo.PatchesFor("openssl", "1.0.1u") {
		if p.Name == "0001-add-darwin64-arm64-target" {
			darwinFound = true
		}
	}
	if !darwinFound {
		t.Error("openssl@1.0.1u did not select 0001-add-darwin64-arm64-target on darwin")
	}
	for _, p := range repo.PatchesFor("openssl", "1.0.1u") {
		if p.Name == "0001-add-darwin64-arm64-target" {
			t.Error("openssl@1.0.1u darwin-only patch unexpectedly selected on linux")
		}
	}

	for _, tc := range []struct{ pkg, version, unwanted string }{
		{"php", "5.0.5", "0001-configure-curl-cflags"},
		{"php", "5.1.6", "0001-configure-curl-cflags"},
	} {
		for _, p := range repo.PatchesFor(tc.pkg, tc.version) {
			if p.Name == tc.unwanted {
				t.Errorf("%s@%s unexpectedly selected %s", tc.pkg, tc.version, tc.unwanted)
			}
		}
	}
}

const curl712URL = "https://curl.se/download/archeology/curl-7.12.0.tar.gz"

// Regression: PHP 5.0-5.5 pin curl 7.12.0. Its Makefile.in regenerates the
// shipped Bison-1.875a getdate.c with the runner's Bison 3.x, which fails to
// compile. The patch scoped to exactly 7.12.0 must apply through phpv's real
// patcher and must not be selected for other curl versions.
func TestCurlGetdatePatch_SelectsOnly712AndApplies(t *testing.T) {
	repo := NewPatchRepository(repoPatchesDir(t), "")

	if got := repo.PatchesFor("curl", "7.12.0"); len(got) == 0 {
		t.Fatal("PatchesFor(curl, 7.12.0) = 0, want the getdate patch")
	}
	for _, v := range []string{"7.12.1", "7.20.0", "8.10.1"} {
		for _, p := range repo.PatchesFor("curl", v) {
			if p.Name == "0001-keep-shipped-getdate-c" {
				t.Fatalf("getdate patch selected for curl %s (it is 7.12.0-only)", v)
			}
		}
	}

	src := fetchSourceTarball(t, curl712URL, "curl-7.12.0", true)
	mk := filepath.Join(src, "lib", "Makefile.in")
	before, err := os.ReadFile(mk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(before), "$(YACC) $(YFLAGS) getdate.y;") {
		t.Fatal("pristine curl 7.12.0 no longer has the getdate regeneration rule")
	}
	applied := 0
	for _, p := range repo.PatchesFor("curl", "7.12.0") {
		if p.Apply == nil { // flags.yaml-only dirs have no patch to apply
			continue
		}
		if err := p.Apply(src); err != nil {
			t.Fatalf("applying %s: %v", p.Name, err)
		}
		applied++
	}
	if applied == 0 {
		t.Fatal("no patch was applied")
	}
	after, err := os.ReadFile(mk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(after), "ships pre-generated by Bison 1.875a") {
		t.Fatalf("patch did not install the guard:\n%s", after)
	}
}

func zlibSourceURL(version string) string {
	if version == "1.2.13" {
		return "https://github.com/madler/zlib/releases/download/v" + version + "/zlib-" + version + ".tar.gz"
	}
	return "https://zlib.net/fossils/zlib-" + version + ".tar.gz"
}

func readZutil(t *testing.T, src string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(src, "zutil.h"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Regression: zlib 1.2.x guarded its classic-MacOS fdopen shim with
// `defined(MACOS) || defined(TARGET_OS_MAC)`. Every modern Apple SDK defines
// TARGET_OS_MAC=1, so on macOS the shim redefined fdopen() to NULL and the
// real <stdio.h> declaration failed to compile under Xcode 16 (CI: PHP 7.4 on
// macOS). The shipped patch must apply through the real repository to the
// versions phpv pins (1.2.13) and to the rest of its declared range, and must
// NOT be selected outside it.
func TestZlibFdopenGuardPatch_AppliesToRealSource(t *testing.T) {
	repo := NewPatchRepository(repoPatchesDir(t), "")

	// Range selection: in-range gets the patch, out-of-range does not.
	for _, v := range []string{"1.2.9", "1.2.11", "1.2.13"} {
		if got := repo.PatchesFor("zlib", v); len(got) != 1 {
			t.Fatalf("PatchesFor(zlib, %s) = %d, want 1", v, len(got))
		}
	}
	for _, v := range []string{"1.2.8", "1.3.0", "1.3.1"} {
		if got := repo.PatchesFor("zlib", v); len(got) != 0 {
			t.Fatalf("PatchesFor(zlib, %s) = %d, want 0 (patch does not apply to this version)", v, len(got))
		}
	}

	// Apply through the real `patch -p1` path against pristine upstream source.
	// 1.2.13 is the pinned version and must always be verified; the lower bound
	// of the range is best-effort (its archive host is less reliable).
	for _, v := range []string{"1.2.13", "1.2.9"} {
		if v != "1.2.13" {
			t.Logf("additionally validating range lower bound %s", v)
		}
		src := fetchSourceTarball(t, zlibSourceURL(v), "zlib-"+v, v == "1.2.13")
		before := readZutil(t, src)
		if !strings.Contains(before, "#if defined(MACOS) || defined(TARGET_OS_MAC)") {
			t.Fatalf("zlib %s: expected buggy guard not present; patch is stale", v)
		}
		patches := repo.PatchesFor("zlib", v)
		for _, p := range patches {
			if err := p.Apply(src); err != nil {
				t.Fatalf("zlib %s: applying %s: %v", v, p.Name, err)
			}
		}
		after := readZutil(t, src)
		if strings.Contains(after, "defined(TARGET_OS_MAC)") {
			t.Fatalf("zlib %s: TARGET_OS_MAC guard still present after patch", v)
		}
		if !strings.Contains(after, "#if defined(MACOS)\n") {
			t.Fatalf("zlib %s: MACOS-only guard missing after patch", v)
		}
	}
}
