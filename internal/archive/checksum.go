package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"strings"
)

// newHasher returns a hash.Hash for the given checksum type.
func newHasher(checksumType string) (hash.Hash, error) {
	switch strings.ToLower(strings.TrimSpace(checksumType)) {
	case "sha256":
		return sha256.New(), nil
	default:
		return nil, fmt.Errorf("unsupported checksum type: %q", checksumType)
	}
}

// MatchesChecksum reports whether the file at path hashes to the expected
// checksum. It is used to re-verify an already-cached file before trusting it.
func MatchesChecksum(path, checksumType, checksumValue string) (bool, error) {
	hasher, err := newHasher(checksumType)
	if err != nil {
		return false, err
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err := io.Copy(hasher, f); err != nil {
		return false, err
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	return strings.EqualFold(got, checksumValue), nil
}
