package build

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func ChmodBuildScripts(ctx context.Context, sourcePath string) error {
	for _, dir := range []string{"build", "ext", "build-aux", "lib", "scripts"} {
		p := filepath.Join(sourcePath, dir)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := exec.CommandContext(ctx, "chmod", "-R", "+x", p).Run(); err != nil {
			return fmt.Errorf("chmod build scripts in %s: %w", p, err)
		}
	}
	for _, script := range []string{"install-sh", "depcomp", "ylwrap", "compile",
		"config.guess", "config.sub", "configure", "missing", "mkinstalldirs"} {
		p := filepath.Join(sourcePath, script)
		if _, err := os.Stat(p); err == nil {
			if err := os.Chmod(p, 0o755); err != nil {
				return fmt.Errorf("chmod %s: %w", p, err)
			}
		}
	}
	return nil
}

func TouchAutotools(sourcePath string) error {
	for _, f := range []string{"aclocal.m4", "Makefile.in", "configure", "config.h.in"} {
		p := filepath.Join(sourcePath, f)
		if _, err := os.Stat(p); err == nil {
			if err := os.Chtimes(p, time.Now(), time.Now()); err != nil {
				return fmt.Errorf("touch %s: %w", p, err)
			}
		}
	}
	return nil
}

func TouchAllGeneratedFiles(sourcePath string) error {
	touch := func(suffix string) error {
		now := time.Now()
		return filepath.Walk(sourcePath, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, suffix) {
				return nil
			}
			if err := os.Chtimes(path, now, now); err != nil {
				return fmt.Errorf("touch %s: %w", path, err)
			}
			return nil
		})
	}
	if err := touch(".am"); err != nil {
		return err
	}
	time.Sleep(time.Second)
	return touch(".in")
}
