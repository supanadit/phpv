package assembler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func (s *Service) assembleWindowsBinary(ctx context.Context, exactVersion, prefix string, spec AssembleSpec, emit func(stage, msg string)) (*AssemblerResult, error) {
	ts := strings.ToLower(strings.TrimSpace(spec.ThreadSafety))
	if ts == "" {
		ts = "nts"
	}

	url, sha256, err := ResolveWindowsBinary(ctx, exactVersion, ts, runtime.GOARCH)
	if err != nil {
		return nil, err
	}

	checksumType := ""
	if sha256 != "" {
		checksumType = "sha256"
	}

	emit("download", fmt.Sprintf("Downloading PHP %s (%s)...", exactVersion, strings.ToUpper(ts)))
	downloaded, err := s.silo.DownloadURL(ctx, url, checksumType, sha256)
	if err != nil {
		return nil, fmt.Errorf("download windows php %s: %w", exactVersion, err)
	}

	emit("extract", fmt.Sprintf("Extracting PHP %s...", exactVersion))
	archivePath := filepath.Join(cacheDir(), filepath.Base(url))
	// MarkInProgress created prefix/.state, so remove prefix before Extract
	// (which skips non-empty destination directories). The caller's defer
	// recreates .state on failure.
	_ = os.RemoveAll(prefix)
	extracted, err := s.silo.Extract(ctx, archivePath, prefix)
	if err != nil {
		return nil, fmt.Errorf("extract windows php %s: %w", exactVersion, err)
	}

	if err := configureWindowsPHPIni(prefix, spec.Extensions); err != nil {
		return nil, fmt.Errorf("configure php.ini: %w", err)
	}

	meta := map[string]string{
		"source":        "prebuilt",
		"thread_safety": ts,
		"arch":          runtime.GOARCH,
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode build metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(prefix, ".build-meta.json"), data, 0o644); err != nil {
		return nil, fmt.Errorf("write build metadata: %w", err)
	}

	emit("done", fmt.Sprintf("PHP %s (%s) installed at %s", exactVersion, strings.ToUpper(ts), prefix))
	return &AssemblerResult{
		DownloadResults: []DownloadResult{{
			Name:       "php",
			Version:    exactVersion,
			Downloaded: downloaded,
			Extracted:  extracted,
		}},
		Version: exactVersion,
		Prefix:  prefix,
	}, nil
}

func configureWindowsPHPIni(prefix string, extensions []string) error {
	iniPath := filepath.Join(prefix, "php.ini")
	if _, err := os.Stat(iniPath); errors.Is(err, fs.ErrNotExist) {
		src := filepath.Join(prefix, "php.ini-development")
		if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
			src = filepath.Join(prefix, "php.ini-production")
		}
		data, err := os.ReadFile(src)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := os.WriteFile(iniPath, data, 0o644); err != nil {
			return err
		}
	}

	raw, err := os.ReadFile(iniPath)
	if err != nil {
		return err
	}
	content := string(raw)
	content = strings.ReplaceAll(content, `;extension_dir = "ext"`, `extension_dir = "ext"`)
	content = strings.ReplaceAll(content, `; extension_dir = "ext"`, `extension_dir = "ext"`)

	for _, ext := range extensions {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" {
			continue
		}
		dllPath := filepath.Join(prefix, "ext", "php_"+ext+".dll")
		if _, err := os.Stat(dllPath); errors.Is(err, fs.ErrNotExist) {
			continue // built-in on Windows
		}

		if ext == "opcache" {
			switch {
			case strings.Contains(content, ";zend_extension=opcache"):
				content = strings.ReplaceAll(content, ";zend_extension=opcache", "zend_extension=opcache")
			case !strings.Contains(content, "zend_extension=opcache"):
				content += "\nzend_extension=opcache\n"
			}
			continue
		}

		switch {
		case strings.Contains(content, ";extension="+ext):
			content = strings.ReplaceAll(content, ";extension="+ext, "extension="+ext)
		case strings.Contains(content, ";extension=php_"+ext+".dll"):
			content = strings.ReplaceAll(content, ";extension=php_"+ext+".dll", "extension=php_"+ext+".dll")
		case !strings.Contains(content, "extension="+ext) && !strings.Contains(content, "extension=php_"+ext+".dll"):
			content += "\nextension=" + ext + "\n"
		}
	}

	return os.WriteFile(iniPath, []byte(content), 0o644)
}
