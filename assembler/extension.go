package assembler

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/supanadit/phpv/domain"
)

// InstallExtension builds a single PHP extension from the PHP source tree
// using phpize. The extension source must be at ext/<name>/ inside the
// PHP source tree. After building, it adds extension=<name>.so to php.ini
// and records the extension in the manifest.
func (s *Service) InstallExtension(ctx context.Context, req domain.ExtensionInstallRequest) error {
	phpVersion, extName, phpSourceDir, phpPrefix, jobs := req.PHPVersion, req.ExtName, req.PHPSourceDir, req.PHPPrefix, req.Jobs
	// Safety check: skip if the extension is already built into PHP.
	// This prevents "Module already loaded" warnings for extensions that
	// are compiled into the PHP binary (e.g. iconv in PHP 8.5+).
	phpBin := filepath.Join(phpPrefix, "bin", "php")
	if fi, err := os.Stat(phpBin); err == nil && !fi.IsDir() {
		cmd := exec.CommandContext(ctx, phpBin, "-m")
		out, err := cmd.Output()
		if err == nil {
			modules := strings.Split(string(out), "\n")
			for _, mod := range modules {
				mod = strings.TrimSpace(mod)
				if strings.EqualFold(mod, extName) {
					return nil
				}
			}
		}
	}

	extDir := filepath.Join(phpSourceDir, "ext", extName)
	if _, err := os.Stat(extDir); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("extension %q not found in PHP source tree at %s", extName, extDir)
	}

	configM4 := filepath.Join(extDir, "config.m4")
	config0M4 := filepath.Join(extDir, "config0.m4")
	if _, err := os.Stat(configM4); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(config0M4); err == nil {
			if err := os.Rename(config0M4, configM4); err != nil {
				return fmt.Errorf("restore config.m4 for %s: %w", extName, err)
			}
		}
	}

	phpize := filepath.Join(phpPrefix, "bin", "phpize")
	if _, err := os.Stat(phpize); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("phpize not found at %s (PHP not installed)", phpize)
	}

	phpConfig := filepath.Join(phpPrefix, "bin", "php-config")
	if _, err := os.Stat(phpConfig); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("php-config not found at %s", phpConfig)
	}

	cmd := exec.CommandContext(ctx, phpize)
	cmd.Dir = extDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("phpize %s: %w\n%s", extName, err, out)
	}

	args := []string{"--with-php-config=" + phpConfig}
	extFlags := s.extensions.GetExtensionConfigureFlags(extName, phpVersion)
	args = append(args, extFlags...)

	configure := exec.CommandContext(ctx, "./configure", args...)
	configure.Dir = extDir
	if out, err := configure.CombinedOutput(); err != nil {
		return fmt.Errorf("configure %s: %w\n%s", extName, err, out)
	}

	make := exec.CommandContext(ctx, "make", fmt.Sprintf("-j%d", jobs))
	make.Dir = extDir
	if out, err := make.CombinedOutput(); err != nil {
		return fmt.Errorf("make %s: %w\n%s", extName, err, out)
	}

	install := exec.CommandContext(ctx, "make", "install")
	install.Dir = extDir
	if out, err := install.CombinedOutput(); err != nil {
		return fmt.Errorf("make install %s: %w\n%s", extName, err, out)
	}

	iniDir := getPHPIniDir(phpPrefix)
	if err := os.MkdirAll(iniDir, 0755); err != nil {
		return fmt.Errorf("create ini dir: %w", err)
	}
	iniPath := filepath.Join(iniDir, "php.ini")
	entry := "extension=" + extName + ".so"
	// Check if the extension line already exists in php.ini to avoid duplicates.
	if data, err := os.ReadFile(iniPath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) == entry {
				return nil
			}
		}
	}
	f, err := os.OpenFile(iniPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open php.ini: %w", err)
	}
	defer f.Close()
	if _, err := f.WriteString(entry + "\n"); err != nil {
		return fmt.Errorf("write php.ini: %w", err)
	}

	manifest, err := s.silo.GetExtensionManifest(phpVersion)
	if err != nil {
		return fmt.Errorf("get extension manifest: %w", err)
	}
	// Deduplicate manifest: skip if this extension is already recorded.
	for _, e := range manifest.Extensions {
		if e.Name == extName {
			return nil
		}
	}
	manifest.Extensions = append(manifest.Extensions, domain.ExtensionState{
		Name:        extName,
		Type:        domain.ExtensionTypeBuiltin,
		InstalledAt: time.Now(),
	})
	if err := s.silo.SaveExtensionManifest(phpVersion, manifest); err != nil {
		return fmt.Errorf("save extension manifest: %w", err)
	}

	return nil
}

// RemoveExtension removes a PHP extension from an installed PHP version.
// It deletes the .so file, removes the extension=<name>.so line from php.ini,
// and updates the extension manifest.
func (s *Service) RemoveExtension(phpVersion, extName, phpPrefix string) error {
	manifest, err := s.silo.GetExtensionManifest(phpVersion)
	if err != nil {
		return fmt.Errorf("get extension manifest: %w", err)
	}

	found := false
	for _, e := range manifest.Extensions {
		if e.Name == extName {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("extension %q is not installed for PHP %s", extName, phpVersion)
	}

	extDir := filepath.Join(phpPrefix, "lib", "php", "extensions")
	removed := false
	filepath.Walk(extDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Name() == extName+".so" {
			os.Remove(path)
			removed = true
		}
		return nil
	})

	iniPath := filepath.Join(getPHPIniDir(phpPrefix), "php.ini")
	if data, err := os.ReadFile(iniPath); err == nil {
		lines := strings.Split(string(data), "\n")
		var kept []string
		for _, line := range lines {
			if strings.TrimSpace(line) != "extension="+extName+".so" {
				kept = append(kept, line)
			}
		}
		os.WriteFile(iniPath, []byte(strings.Join(kept, "\n")), 0644)
	}

	var remaining []domain.ExtensionState
	for _, e := range manifest.Extensions {
		if e.Name != extName {
			remaining = append(remaining, e)
		}
	}
	manifest.Extensions = remaining
	if err := s.silo.SaveExtensionManifest(phpVersion, manifest); err != nil {
		return fmt.Errorf("save extension manifest: %w", err)
	}

	if !removed {
		return fmt.Errorf("extension %q .so file not found at %s", extName, extDir)
	}
	return nil
}
