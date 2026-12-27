package launchers

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderWindowsShim(t *testing.T) {
	svc := &Service{bin: t.TempDir()}

	binOut, err := svc.renderWindowsShim(shimDef{Name: "php", Kind: kindBinary})
	if err != nil {
		t.Fatalf("renderWindowsShim binary: %v", err)
	}
	if !strings.Contains(binOut, generatedMarker) {
		t.Fatalf("missing generatedMarker in binary shim")
	}
	if !strings.Contains(binOut, `%PHPV_PREFIX%\bin\php.exe`) || !strings.Contains(binOut, `%PHPV_PREFIX%\php.exe`) {
		t.Fatalf("expected both bin\\php.exe and root php.exe lookup in:\n%s", binOut)
	}

	compOut, err := svc.renderWindowsShim(shimDef{Name: "composer", Kind: kindPhar, PharRel: "phar/composer.phar"})
	if err != nil {
		t.Fatalf("renderWindowsShim composer: %v", err)
	}
	if !strings.Contains(compOut, `COMPOSER_HOME=%PHPV_PREFIX%\composer`) {
		t.Fatalf("expected COMPOSER_HOME in composer shim")
	}
	if !strings.Contains(compOut, `phpv rehash`) {
		t.Fatalf("expected phpv rehash in composer shim")
	}

	vbinOut, err := svc.renderWindowsShim(shimDef{Name: "phpunit", Kind: kindVendorBin})
	if err != nil {
		t.Fatalf("renderWindowsShim vendor bin: %v", err)
	}
	if !strings.Contains(vbinOut, `%PHPV_PREFIX%\composer\vendor\bin\phpunit`) {
		t.Fatalf("expected vendor bin path in vendor-bin shim")
	}
}

func TestPruneStaleShims_PreservesPhpvExe(t *testing.T) {
	binDir := t.TempDir()
	svc := &Service{bin: binDir}

	phpvExe := filepath.Join(binDir, "phpv.exe")
	if err := os.WriteFile(phpvExe, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	staleCmd := filepath.Join(binDir, "oldtool.cmd")
	if err := os.WriteFile(staleCmd, []byte("@echo off\r\nREM "+generatedMarker+"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := svc.pruneStaleShims(map[string]bool{}); err != nil {
		t.Fatalf("pruneStaleShims: %v", err)
	}

	if _, err := os.Stat(phpvExe); err != nil {
		t.Fatalf("phpv.exe should be preserved: %v", err)
	}
	if _, err := os.Stat(staleCmd); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale .cmd shim should be pruned")
	}
}
