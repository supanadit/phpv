package mirror

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

const lockFileName = ".sync.lock"

// lockTree serializes patch-tree mutations across processes sharing the tree.
func (s *Service) lockTree(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return nil, fmt.Errorf("prepare patch tree root %s: %w", s.root, err)
	}
	l, err := acquireFileLock(ctx, filepath.Join(s.root, lockFileName))
	if err != nil {
		return nil, fmt.Errorf("lock patch tree: %w", err)
	}
	return l.release, nil
}
