package memory

import (
	"strings"
	"testing"

	"github.com/supanadit/phpv/domain"
)

func TestRegistryRepository_List_PHP(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.List("php", false, "")
	if err != nil {
		t.Fatalf("List(php, false, \"\") returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("List(php, false, \"\") returned empty result")
	}

	first := got[0]
	if first.Name != "php" {
		t.Fatalf("first entry.Name = %q, want php", first.Name)
	}
	if first.Type != "source_code" {
		t.Fatalf("first entry.Type = %q, want source_code", first.Type)
	}
	if !strings.Contains(first.URL, "https://www.php.net/distributions/") {
		t.Fatalf("first entry.URL = %q, missing php.net domain", first.URL)
	}
	if first.OS != "all" {
		t.Fatalf("first entry.OS = %q, want %q", first.OS, "all")
	}
}

func TestRegistryRepository_List_PHP_ChecksumFilter(t *testing.T) {
	repo := NewRegistryRepository()

	// checksum=false returns all entries (including those without checksums)
	all, err := repo.List("php", false, "")
	if err != nil {
		t.Fatalf("List(php, false, \"\") returned error: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("List(php, false, \"\") returned empty result")
	}

	// checksum=true returns only entries that have checksums
	onlyWithChecksum, err := repo.List("php", true, "")
	if err != nil {
		t.Fatalf("List(php, true, \"\") returned error: %v", err)
	}
	if len(onlyWithChecksum) != 18 {
		t.Fatalf("List(php, true, \"\") returned %d entries, want 12", len(onlyWithChecksum))
	}
	wantChecksums := map[string]string{
		"8.3.38": "ca6f298ed88d636d0e5ae32e48d4676f9046ef1d1b7acdea8384a92a1e789c2e",
		"8.6.1":  "32684d9c10e9a412d7eec42697010f08eeef7fa225f28fef20fda95740c24018",
		"8.2.37": "39f30a037ac1370d4bc4a656d40f73c4997b83bcabebb458c4f64a23e97f2ee1",
		"8.4.29": "af98d3953944696a41a2264fbea8551170ebbcc933527dc846d93ff17849097a",
		"8.5.14": "d8dc44125cc86137dbd5d8fa15852ecf319705c07d67ee8068656ee385742ca1",
		"8.1.34": "3c5b060ec8e0d5dd1d8237823f3161cc8bc5342aab3c46893eba9857759c4bfa",
		"8.6.0":  "62337dccde3d9fcc39797d4529f42637613036eaf3875353c206874e5813a3c1",
		"8.5.13": "3aeb20a7e667e197929747f76047409196f91f0172357439319cba344df8b3e1",
		"8.4.28": "deffc88c60fcfb99f683a9f6689e9c91cf41b7cba50bd5f01a232a98c27f2cd4",
		"8.3.37": "cdd2ed867cb104ececff7c0292142c807c68a6b6da1b114ead4d586fba628a4f",
		"8.2.36": "c871dbdc1cd3d898e48632c8b5fcc73f1b0e1cbb15ef816579ced7f2ae1696a8",
		"8.5.12": "81a0f450349e84b08eb43faa85f8a4c835684f3cc1c50471775d1317a046c525",
		"8.4.27": "5bafed9994c1a49796b25b5f61c22c9183bfe046b6acc7b363842d03c77f972f",
		"8.3.36": "c93f3441f87f6ab156bef4432db215d7e61ca2c0183bb3a2aa28d9886ab59f53",
		"8.2.35": "9db4204f0a2d1911277ae832185e07bb4c3b3559772753a70d2968ca346d6910",
		"8.5.10": "f5c0ac99b85b3d677de475c2e4f509f9b4f54663f3ee5a84d6d9481a521d4100",
		"8.4.25": "5cde1da976b728fa09e6b549a4c8afcd0c180337028dacf34f73b11be50253db",
		"8.5.8":  "6ebc55e52af4396385e689f7af0f28944fbbf966843433b573e9dc1dc03df539",
	}
	for _, r := range onlyWithChecksum {
		if r.ChecksumType != "sha256" {
			t.Fatalf("%s ChecksumType = %q, want sha256", r.Version, r.ChecksumType)
		}
		want, ok := wantChecksums[r.Version]
		if !ok {
			t.Fatalf("unexpected checksum entry for version %q", r.Version)
		}
		if r.ChecksumValue != want {
			t.Fatalf("%s ChecksumValue = %q, want %q", r.Version, r.ChecksumValue, want)
		}
	}

	// checksum=true for a package with no checksums returns empty
	none, err := repo.List("cmake", true, "")
	if err != nil {
		t.Fatalf("List(cmake, true, \"\") returned error: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("List(cmake, true, \"\") returned %d entries, want 0", len(none))
	}
}

func TestRegistryRepository_List_CMake(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.List("cmake", false, "")
	if err != nil {
		t.Fatalf("List(cmake) returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("List(cmake) returned empty result")
	}

	first := got[0]
	if first.Name != "cmake" {
		t.Fatalf("first entry.Name = %q, want cmake", first.Name)
	}
	if first.Type != "binary" {
		t.Fatalf("first entry.Type = %q, want binary", first.Type)
	}
	if !strings.Contains(first.URL, "github.com/Kitware/CMake") {
		t.Fatalf("first entry.URL = %q, missing github.com/Kitware/CMake", first.URL)
	}
	if first.OS != "linux" {
		t.Fatalf("first entry.OS = %q, want linux", first.OS)
	}
}

func TestRegistryRepository_List_CMake_OSSilter(t *testing.T) {
	repo := NewRegistryRepository()

	// Requesting linux returns cmake entries
	linux, err := repo.List("cmake", false, "linux")
	if err != nil {
		t.Fatalf("List(cmake, false, linux) returned error: %v", err)
	}
	if len(linux) == 0 {
		t.Fatal("List(cmake, false, linux) returned empty result")
	}
	for _, r := range linux {
		if r.OS != "linux" {
			t.Fatalf("entry.OS = %q, want linux", r.OS)
		}
	}

	// Requesting darwin returns no cmake entries (cmake is linux-only)
	darwin, err := repo.List("cmake", false, "darwin")
	if err != nil {
		t.Fatalf("List(cmake, false, darwin) returned error: %v", err)
	}
	if len(darwin) != 0 {
		t.Fatalf("List(cmake, false, darwin) returned %d entries, want 0", len(darwin))
	}
}

func TestRegistryRepository_List_PHP_OSFilter_AllOSIncluded(t *testing.T) {
	repo := NewRegistryRepository()

	// PHP is OS-agnostic, so requesting linux should still return all entries
	linux, err := repo.List("php", false, "linux")
	if err != nil {
		t.Fatalf("List(php, false, linux) returned error: %v", err)
	}
	all, err := repo.List("php", false, "")
	if err != nil {
		t.Fatalf("List(php, false, \"\") returned error: %v", err)
	}
	if len(linux) != len(all) {
		t.Fatalf("List(php, false, linux) returned %d entries, want %d (same as no OS filter)", len(linux), len(all))
	}
}

func TestRegistryRepository_List_Perl(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.List("perl", false, "")
	if err != nil {
		t.Fatalf("List(perl) returned error: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("List(perl) returned empty result")
	}

	for _, r := range got {
		if r.Name != "perl" {
			t.Fatalf("entry.Name = %q, want perl", r.Name)
		}
		if r.Type != "source_code" {
			t.Fatalf("entry.Type = %q, want source_code", r.Type)
		}
		if r.OS != "all" {
			t.Fatalf("entry.OS = %q, want %q", r.OS, "all")
		}
		if !strings.Contains(r.URL, "https://www.cpan.org/src/5.0/") {
			t.Fatalf("entry.URL = %q, missing cpan.org domain", r.URL)
		}
	}

	wantExt := map[string]string{
		"5.18.4": "tar.bz2",
		"5.20.0": "tar.gz",
		"5.42.1": "tar.gz",
	}
	for _, r := range got {
		if expected, ok := wantExt[r.Version]; ok {
			if !strings.HasSuffix(r.URL, "."+expected) {
				t.Fatalf("perl %s URL = %q, want extension .%s", r.Version, r.URL, expected)
			}
		}
	}
}

func TestRegistryRepository_List_Unknown(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.List("unknown", false, "")
	if err == nil {
		t.Fatal("List(unknown) expected error, got nil")
	}
	if got != nil {
		t.Fatalf("List(unknown) result = %v, want nil", got)
	}
}

func TestRegistryRepository_List_ConsistentShape(t *testing.T) {
	repo := NewRegistryRepository()
	packages := []string{"php", "cmake", "perl"}
	for _, name := range packages {
		entries, err := repo.List(name, false, "")
		if err != nil {
			t.Fatalf("List(%q) returned error: %v", name, err)
		}
		for i, e := range entries {
			if e.Name == "" || e.Type == "" || e.URL == "" || e.Version == "" || e.OS == "" {
				t.Fatalf("List(%q)[%d] has empty field: %+v", name, i, e)
			}
		}
	}
}

func TestRegistryRepository_List_PHP_SortedByVersion(t *testing.T) {
	repo := NewRegistryRepository()
	entries, err := repo.List("php", false, "")
	if err != nil {
		t.Fatalf("List(php) returned error: %v", err)
	}
	// BuildRanges lists major versions in the order they are provided (8, 7, 5, 4).
	if entries[0].Version != "8.0.0" {
		t.Fatalf("first php version = %q, want 8.0.0", entries[0].Version)
	}

	found400 := false
	for _, e := range entries {
		if e.Version == "4.0.0" {
			found400 = true
			break
		}
	}
	if !found400 {
		t.Fatal("expected version 4.0.0 somewhere in php list")
	}
}

func TestRegistryRepository_Get_PHP(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.Get("php", "8.0.0", false, "")
	if err != nil {
		t.Fatalf("Get(php, 8.0.0) returned error: %v", err)
	}
	if got.Name != "php" {
		t.Fatalf("Get(php, 8.0.0).Name = %q, want php", got.Name)
	}
	if got.Version != "8.0.0" {
		t.Fatalf("Get(php, 8.0.0).Version = %q, want 8.0.0", got.Version)
	}
	if !strings.Contains(got.URL, "https://www.php.net/distributions/php-8.0.0.tar.gz") {
		t.Fatalf("Get(php, 8.0.0).URL = %q, want php.net URL", got.URL)
	}
}

func TestRegistryRepository_Get_PHP_WithChecksum(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.Get("php", "8.5.8", true, "")
	if err != nil {
		t.Fatalf("Get(php, 8.5.8, true) returned error: %v", err)
	}
	if got.Version != "8.5.8" {
		t.Fatalf("Get(php, 8.5.8, true).Version = %q, want 8.5.8", got.Version)
	}
	if got.ChecksumType != "sha256" {
		t.Fatalf("Get(php, 8.5.8, true).ChecksumType = %q, want sha256", got.ChecksumType)
	}
	want := "6ebc55e52af4396385e689f7af0f28944fbbf966843433b573e9dc1dc03df539"
	if got.ChecksumValue != want {
		t.Fatalf("Get(php, 8.5.8, true).ChecksumValue = %q, want %q", got.ChecksumValue, want)
	}
}

func TestRegistryRepository_Get_PHP_VersionNotFound(t *testing.T) {
	repo := NewRegistryRepository()
	_, err := repo.Get("php", "99.99.99", false, "")
	if err == nil {
		t.Fatal("Get(php, 99.99.99) expected error, got nil")
	}
}

func TestRegistryRepository_Get_UnknownPackage(t *testing.T) {
	repo := NewRegistryRepository()
	_, err := repo.Get("unknown", "1.0.0", false, "")
	if err == nil {
		t.Fatal("Get(unknown, 1.0.0) expected error, got nil")
	}
}

func TestRegistryRepository_Get_CMake_OSSFilter(t *testing.T) {
	repo := NewRegistryRepository()

	// cmake is linux-only; requesting linux returns the entry
	got, err := repo.Get("cmake", "3.27.6", false, "linux")
	if err != nil {
		t.Fatalf("Get(cmake, 3.27.6, linux) returned error: %v", err)
	}
	if got.Version != "3.27.6" {
		t.Fatalf("Get(cmake, 3.27.6, linux).Version = %q, want 3.27.6", got.Version)
	}

	// Requesting darwin returns error (cmake is linux-only)
	_, err = repo.Get("cmake", "3.27.6", false, "darwin")
	if err == nil {
		t.Fatal("Get(cmake, 3.27.6, darwin) expected error, got nil")
	}
}

func TestRegistryRepository_Get_PHP_ChecksumFilter(t *testing.T) {
	repo := NewRegistryRepository()

	// PHP 8.5.8 has a checksum, so it is returned when checksum=true
	got, err := repo.Get("php", "8.5.8", true, "")
	if err != nil {
		t.Fatalf("Get(php, 8.5.8, true) returned error: %v", err)
	}
	if got.ChecksumType != "sha256" {
		t.Fatalf("Get(php, 8.5.8, true).ChecksumType = %q, want sha256", got.ChecksumType)
	}

	// PHP 8.0.0 has no checksum, so it is not found when checksum=true
	_, err = repo.Get("php", "8.0.0", true, "")
	if err == nil {
		t.Fatal("Get(php, 8.0.0, true) expected error, got nil")
	}
}

func TestRegistryRepository_Get_Perl(t *testing.T) {
	repo := NewRegistryRepository()
	got, err := repo.Get("perl", "5.42.1", false, "")
	if err != nil {
		t.Fatalf("Get(perl, 5.42.1) returned error: %v", err)
	}
	if got.Version != "5.42.1" {
		t.Fatalf("Get(perl, 5.42.1).Version = %q, want 5.42.1", got.Version)
	}
	if !strings.HasSuffix(got.URL, ".tar.gz") {
		t.Fatalf("Get(perl, 5.42.1).URL = %q, want .tar.gz suffix", got.URL)
	}
}

func TestRegistryRepository_Get_CURL_ArcheologyURL(t *testing.T) {
	repo := NewRegistryRepository()

	// curl <= 7.29.0 is only hosted under /download/archeology/ on curl.se;
	// the flat /download/ path returns 404 for those releases.
	for _, version := range []string{"7.12.0", "7.20.0"} {
		got, err := repo.Get("curl", version, false, "")
		if err != nil {
			t.Fatalf("Get(curl, %s) returned error: %v", version, err)
		}
		want := "https://curl.se/download/archeology/curl-" + version + ".tar.gz"
		if got.URL != want {
			t.Errorf("Get(curl, %s).URL = %q, want %q", version, got.URL, want)
		}
	}

	// Modern releases stay on the flat /download/ path. (7.30.0–7.54.x also
	// resolve flat, but those versions are not currently listed in the registry;
	// the oldest flat-path version listed is 7.80.0.)
	for _, version := range []string{"7.80.0", "8.10.1"} {
		got, err := repo.Get("curl", version, false, "")
		if err != nil {
			t.Fatalf("Get(curl, %s) returned error: %v", version, err)
		}
		want := "https://curl.se/download/curl-" + version + ".tar.gz"
		if got.URL != want {
			t.Errorf("Get(curl, %s).URL = %q, want %q", version, got.URL, want)
		}
	}
}

func TestRegistryRepository_Get_CURL_Checksums(t *testing.T) {
	repo := NewRegistryRepository()

	wantChecksums := map[string]string{
		"7.20.0": "e12d06b551c5c9d3420b0eda20eb2861a6daab032c4d6d8fab07b56f34c8a848",
		"7.12.0": "43dcb0419453e48d6b4f3883e80a55de5da5811c0a519133f10bcc59d9412e07",
	}
	for version, want := range wantChecksums {
		got, err := repo.Get("curl", version, true, "")
		if err != nil {
			t.Fatalf("Get(curl, %s, checksum=true) returned error: %v", version, err)
		}
		if got.ChecksumType != "sha256" {
			t.Errorf("curl %s ChecksumType = %q, want sha256", version, got.ChecksumType)
		}
		if got.ChecksumValue != want {
			t.Errorf("curl %s ChecksumValue = %q, want %q", version, got.ChecksumValue, want)
		}
	}
}

func TestRegistryRepository_CURL_7_12_1_Removed(t *testing.T) {
	repo := NewRegistryRepository()

	// curl 7.12.1 was never published on curl.se (not even in the archeology
	// archive), so the registry must not offer it as a downloadable version.
	entries, err := repo.List("curl", false, "")
	if err != nil {
		t.Fatalf("List(curl) returned error: %v", err)
	}
	for _, e := range entries {
		if e.Version == "7.12.1" {
			t.Fatal("List(curl) contains 7.12.1, which is not downloadable from curl.se")
		}
	}
}

var _ domain.Registry = domain.Registry{}

// Regression: the default branch used to discard listSecondary's result and
// always return "unknown package", breaking icu/bison/re2c/httpd/... resolves
// (PHP 7.x needs icu@63.1 and could not install at all).
func TestRegistryRepository_List_SecondaryPackages(t *testing.T) {
	repo := NewRegistryRepository()
	for _, name := range []string{"icu", "bison", "re2c", "autoconf", "httpd"} {
		got, err := repo.List(name, false, "")
		if err != nil {
			t.Fatalf("List(%q) returned error: %v", name, err)
		}
		if len(got) == 0 {
			t.Fatalf("List(%q) returned empty result", name)
		}
	}
	if _, err := repo.Get("icu", "63.1", false, ""); err != nil {
		t.Fatalf("Get(icu, 63.1) returned error: %v", err)
	}
	if _, err := repo.List("definitely-not-a-package", false, ""); err == nil {
		t.Fatal("List(unknown) returned nil error, want unknown package")
	}
}
