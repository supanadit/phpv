package update

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/supanadit/phpv/domain"
)

type Service struct {
	repo    UpdateRepository
	version string
}

func NewService(repo UpdateRepository, version string) *Service {
	return &Service{repo: repo, version: version}
}

func (s *Service) CheckForUpdate() (latest string, hasUpdate bool, err error) {
	rel, err := s.repo.FetchLatestRelease()
	if err != nil {
		return "", false, err
	}

	latest = rel.TagName
	if s.version == "dev" || s.version == "" {
		return latest, true, nil
	}
	if s.version == latest {
		return latest, false, nil
	}
	return latest, true, nil
}

func (s *Service) SelfUpdate(ctx context.Context, out io.Writer) error {
	if out == nil {
		out = io.Discard
	}
	latest, hasUpdate, err := s.CheckForUpdate()
	if err != nil {
		return err
	}
	if !hasUpdate {
		fmt.Fprintf(out, "Already up to date (%s)\n", s.version)
		return nil
	}

	fmt.Fprintf(out, "Updating from %s to %s...\n", s.version, latest)

	rel, err := s.repo.FetchLatestRelease()
	if err != nil {
		return fmt.Errorf("fetch release: %w", err)
	}

	// Asset name uses the TARGET version (latest), not the current version.
	// Release artifacts are named: phpv-{tag}-{goos}-{goarch}
	myAsset := assetName(latest)
	var downloadURL string
	var assetSize int64
	for _, a := range rel.Assets {
		if a.Name == myAsset {
			downloadURL = a.DownloadURL
			assetSize = a.Size
			break
		}
	}
	if downloadURL == "" {
		return fmt.Errorf("no release asset found for %s (available: %s)", myAsset, listAssetNames(rel.Assets))
	}

	var checksumsURL string
	for _, a := range rel.Assets {
		if a.Name == "checksums.txt" || a.Name == "sha256sums.txt" {
			checksumsURL = a.DownloadURL
			break
		}
	}

	execPath, err := s.repo.ExecutablePath()
	if err != nil {
		return fmt.Errorf("get executable path: %w", err)
	}

	execDir := filepath.Dir(execPath)
	if err := s.repo.MkdirAll(execDir, 0o755); err != nil {
		return fmt.Errorf("ensure exec dir: %w", err)
	}

	testFile := filepath.Join(execDir, ".phpv_update_test")
	if err := s.repo.WriteFile(testFile, []byte{}, 0o644); err != nil {
		return fmt.Errorf("cannot write to %s (try running with sudo): %w", execDir, err)
	}
	s.repo.Remove(testFile)

	tmpFile := filepath.Join(execDir, ".phpv_update_download")
	fmt.Fprintf(out, "Downloading %s (%d bytes)...\n", downloadURL, assetSize)

	if err := s.repo.DownloadFile(ctx, downloadURL, tmpFile); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	if checksumsURL != "" {
		fmt.Fprintln(out, "Verifying checksum...")
		cs, err := s.repo.FetchChecksums(checksumsURL)
		if err != nil {
			s.repo.Remove(tmpFile)
			return fmt.Errorf("fetch checksums: %w", err)
		}
		expectedHash, ok := cs[myAsset]
		if !ok {
			s.repo.Remove(tmpFile)
			return fmt.Errorf("no checksum found for %s", myAsset)
		}
		if err := s.repo.VerifyChecksum(tmpFile, expectedHash); err != nil {
			s.repo.Remove(tmpFile)
			return fmt.Errorf("checksum verification failed: %w", err)
		}
		fmt.Fprintln(out, "✓ Checksum verified")
	}

	if err := s.repo.Chmod(tmpFile, 0o755); err != nil {
		s.repo.Remove(tmpFile)
		return fmt.Errorf("chmod temp file: %w", err)
	}

	backupFile := execPath + ".bak"
	s.repo.Remove(backupFile)

	if err := s.repo.Rename(execPath, backupFile); err != nil {
		s.repo.Remove(tmpFile)
		return fmt.Errorf("backup current binary: %w", err)
	}

	if err := s.repo.Rename(tmpFile, execPath); err != nil {
		s.repo.Rename(backupFile, execPath)
		s.repo.Remove(tmpFile)
		return fmt.Errorf("replace binary: %w", err)
	}

	s.repo.Remove(backupFile)
	fmt.Fprintf(out, "✓ Updated to %s\n", latest)
	return nil
}

// assetName constructs the release asset name for a given version.
// Must match the naming convention in .github/workflows/release.yaml:
//
//	phpv-{tag}-{goos}-{goarch}
func assetName(version string) string {
	return fmt.Sprintf("phpv-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
}

func listAssetNames(assets []Asset) string {
	var names []string
	for _, a := range assets {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

type Release = domain.Release

type Asset = domain.ReleaseAsset

type UpdateRepository interface {
	FetchLatestRelease() (Release, error)
	DownloadFile(ctx context.Context, url, destPath string) error
	FetchChecksums(url string) (map[string]string, error)
	VerifyChecksum(filePath, expectedHash string) error
	ExecutablePath() (string, error)
	Stat(path string) (os.FileInfo, error)
	MkdirAll(path string, perm os.FileMode) error
	WriteFile(path string, data []byte, perm os.FileMode) error
	Remove(path string) error
	Chmod(path string, mode os.FileMode) error
	Rename(oldPath, newPath string) error
	Getenv(key string) string
}
