package archive

import (
	"archive/tar"
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func ExtractTar(tr *tar.Reader, tmpDir string) error {
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("tar read: %w", err)
		}

		target := filepath.Join(tmpDir, header.Name)

		// Guard against path traversal.
		if !strings.HasPrefix(filepath.Clean(target), filepath.Clean(tmpDir)+string(os.PathSeparator)) {
			continue
		}

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(header.Mode)); err != nil {
				return fmt.Errorf("mkdir %s: %w", target, err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("mkdir for %s: %w", target, err)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return fmt.Errorf("create %s: %w", target, err)
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return fmt.Errorf("write %s: %w", target, err)
			}
			out.Close()
			_ = os.Chtimes(target, header.ModTime, header.ModTime)
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("mkdir for symlink %s: %w", target, err)
			}
			os.Symlink(header.Linkname, target)
		}
	}
}

func ExtractXz(ctx context.Context, archivePath string, tmpDir string, destDir string) (bool, error) {
	tempTar, err := os.CreateTemp("", "phpv-xz-*.tar")
	if err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("create temp tar: %w", err)
	}
	tempPath := tempTar.Name()
	defer func() {
		tempTar.Close()
		os.Remove(tempPath)
	}()

	cmd := exec.CommandContext(ctx, "xz", "-dc", archivePath)
	cmd.Stdout = tempTar
	if err := cmd.Run(); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("xz decompression: %w", err)
	}
	if _, err := tempTar.Seek(0, io.SeekStart); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("seek temp tar: %w", err)
	}

	if err := ExtractTar(tar.NewReader(tempTar), tmpDir); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("extract %s: %w", archivePath, err)
	}

	// Guard: atomic rename.
	if err := os.Rename(tmpDir, destDir); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("move %s to %s: %w", tmpDir, destDir, err)
	}

	return true, nil
}

// ExtractZip extracts a .zip archive into destDir using a .tmp staging directory
// and atomic rename.
func ExtractZip(archivePath string, tmpDir string, destDir string) (bool, error) {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("open zip %s: %w", archivePath, err)
	}

	cleanTmp := filepath.Clean(tmpDir)
	for _, f := range r.File {
		target := filepath.Join(cleanTmp, f.Name)
		cleanTarget := filepath.Clean(target)
		if cleanTarget != cleanTmp && !strings.HasPrefix(cleanTarget, cleanTmp+string(os.PathSeparator)) {
			continue
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				r.Close()
				os.RemoveAll(tmpDir)
				return false, fmt.Errorf("mkdir %s: %w", cleanTarget, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			r.Close()
			os.RemoveAll(tmpDir)
			return false, fmt.Errorf("mkdir for %s: %w", cleanTarget, err)
		}

		if err := extractZipFile(f, cleanTarget); err != nil {
			r.Close()
			os.RemoveAll(tmpDir)
			return false, err
		}
	}

	if err := r.Close(); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("close zip %s: %w", archivePath, err)
	}

	if err := os.Rename(tmpDir, destDir); err != nil {
		os.RemoveAll(tmpDir)
		return false, fmt.Errorf("move %s to %s: %w", tmpDir, destDir, err)
	}

	return true, nil
}

func extractZipFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("open zip entry %s: %w", f.Name, err)
	}
	defer rc.Close()

	mode := f.Mode()
	if mode == 0 {
		mode = 0o644
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", target, err)
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return fmt.Errorf("write %s: %w", target, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %s: %w", target, err)
	}
	_ = os.Chtimes(target, f.Modified, f.Modified)
	return nil
}
