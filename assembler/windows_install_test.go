package assembler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigureWindowsPHPIni(t *testing.T) {
	prefix := t.TempDir()
	extDir := filepath.Join(prefix, "ext")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dll := range []string{"php_curl.dll", "php_mbstring.dll", "php_opcache.dll"} {
		if err := os.WriteFile(filepath.Join(extDir, dll), []byte("dll"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	iniDev := `;extension_dir = "ext"
;extension=curl
;extension=mbstring
;zend_extension=opcache
`
	if err := os.WriteFile(filepath.Join(prefix, "php.ini-development"), []byte(iniDev), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := configureWindowsPHPIni(prefix, []string{"curl", "mbstring", "opcache", "json"}); err != nil {
		t.Fatalf("configureWindowsPHPIni: %v", err)
	}

	gotBytes, err := os.ReadFile(filepath.Join(prefix, "php.ini"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(gotBytes)
	for _, want := range []string{
		`extension_dir = "ext"`,
		"\nextension=curl\n",
		"\nextension=mbstring\n",
		"\nzend_extension=opcache\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("php.ini missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "extension=json") {
		t.Fatalf("built-in extension without DLL should not be added:\n%s", got)
	}
}
