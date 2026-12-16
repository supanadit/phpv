package args

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDetectShell(t *testing.T) {
	t.Setenv("SHELL", "")
	got := detectShell()
	if runtime.GOOS == "windows" && got != "pwsh" {
		t.Fatalf("detectShell() on windows with empty SHELL = %q, want pwsh", got)
	}
	if runtime.GOOS != "windows" && got != "bash" {
		t.Fatalf("detectShell() on unix with empty SHELL = %q, want bash", got)
	}

	t.Setenv("SHELL", `C:\Program Files\PowerShell\7\pwsh.exe`)
	if got := detectShell(); got != "pwsh" {
		t.Fatalf("detectShell() with pwsh.exe = %q, want pwsh", got)
	}

	t.Setenv("SHELL", "/usr/bin/zsh")
	if got := detectShell(); got != "zsh" {
		t.Fatalf("detectShell() with /usr/bin/zsh = %q, want zsh", got)
	}
}

func TestInitPwshPath(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if !strings.Contains(bin, string(filepath.Separator)) {
		t.Fatalf("expected OS-native path separator in %q", bin)
	}
}

func TestFindPHPBinary(t *testing.T) {
	prefix := t.TempDir()
	if got := findPHPBinary(prefix); got != "" {
		t.Fatalf("expected empty for empty prefix, got %q", got)
	}

	if runtime.GOOS == "windows" {
		rootPHP := filepath.Join(prefix, "php.exe")
		if err := os.WriteFile(rootPHP, []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := findPHPBinary(prefix); got != rootPHP {
			t.Fatalf("findPHPBinary = %q, want %q", got, rootPHP)
		}
	} else {
		binDir := filepath.Join(prefix, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		binPHP := filepath.Join(binDir, "php")
		if err := os.WriteFile(binPHP, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if got := findPHPBinary(prefix); got != binPHP {
			t.Fatalf("findPHPBinary = %q, want %q", got, binPHP)
		}
	}
}
