package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func Download(ctx context.Context, client *http.Client, dir string, url string, checksumType string, checksumValue string) (downloaded bool, err error) {
	filename := filepath.Base(url)
	if filename == "" || filename == "." || filename == "/" {
		return false, fmt.Errorf("cannot determine filename from URL: %s", url)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, fmt.Errorf("create silo directory %s: %w", dir, err)
	}

	finalPath := filepath.Join(dir, filename)
	tmpPath := partPath(finalPath, url)

	// Skip: file already exists with content. When a checksum is available the
	// existing file is re-verified so a corrupt or truncated file left behind by
	// an interrupted run is not silently trusted — it is removed and re-downloaded.
	if info, err := os.Stat(finalPath); err == nil && info.Size() > 0 {
		if checksumType != "" && checksumValue != "" {
			ok, err := MatchesChecksum(finalPath, checksumType, checksumValue)
			if err != nil {
				return false, fmt.Errorf("verify existing %s: %w", filename, err)
			}
			if !ok {
				_ = os.Remove(finalPath)
			} else {
				// Guard: clean up any stale .part file even when skipping, so it
				// doesn't linger from a previous interrupted run of a different
				// package that happened to use the same filename.
				_ = os.Remove(tmpPath)
				return false, nil
			}
		} else {
			// Guard: clean up any stale .part file even when skipping, so it
			// doesn't linger from a previous interrupted run of a different
			// package that happened to use the same filename.
			_ = os.Remove(tmpPath)
			return false, nil
		}
	}

	// Guard: remove stale .part file from a previous interrupted run.
	_ = os.Remove(tmpPath)

	// Start the HTTP request.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, fmt.Errorf("create request for %s: %w", url, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("download %s: unexpected status %s", url, resp.Status)
	}

	verify := checksumType != "" && checksumValue != ""

	var hasher hash.Hash
	if verify {
		hasher, err = newHasher(checksumType)
		if err != nil {
			return false, err
		}
	}

	// Create the temp file.
	tmp, err := os.Create(tmpPath)
	if err != nil {
		return false, fmt.Errorf("create temp file %s: %w", tmpPath, err)
	}

	// Guard: if we panic or the process is killed mid-write, the deferred
	// cleanup removes the .part file so the next run starts fresh.
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpPath)
	}

	var body io.Reader = resp.Body
	if verify {
		body = io.TeeReader(resp.Body, hasher)
	}

	written, err := io.Copy(tmp, body)
	if err != nil {
		cleanup()
		return false, fmt.Errorf("write %s: %w", tmpPath, err)
	}

	// Guard: a server that closes the connection early (truncated download)
	// can make io.Copy return cleanly. When the server advertised a
	// Content-Length, require the bytes written to match it so a partial
	// file is never committed to the silo.
	if resp.ContentLength >= 0 && written != resp.ContentLength {
		cleanup()
		return false, fmt.Errorf("download %s: truncated (expected %d bytes, got %d)",
			filename, resp.ContentLength, written)
	}

	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return false, fmt.Errorf("close %s: %w", tmpPath, err)
	}

	if verify {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, checksumValue) {
			os.Remove(tmpPath)
			return false, fmt.Errorf("checksum mismatch for %s: expected %s, got %s",
				filename, checksumValue, got)
		}
	}

	// Guard: atomic rename — the final file appears only when the download
	// and checksum verification are fully complete. If the rename fails the
	// .part file is cleaned up.
	if err := os.Rename(tmpPath, finalPath); err != nil {
		os.Remove(tmpPath)
		return false, fmt.Errorf("move %s to %s: %w", tmpPath, finalPath, err)
	}

	return true, nil
}

// partPath returns the temporary download path for a URL. The URL digest keeps
// concurrent downloads that share a basename from colliding on the same .part
// file while still giving retries of the same URL a stable name to clean up.
func partPath(finalPath, url string) string {
	sum := sha256.Sum256([]byte(url))
	return finalPath + "." + hex.EncodeToString(sum[:6]) + ".part"
}
