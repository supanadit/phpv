// Package replace swaps a freshly built directory into place while keeping
// the previous contents recoverable if the build fails.
package replace

import (
	"fmt"
	"os"
	"path/filepath"
)

// Dir moves prefix aside to prefix+".bak", runs build, and either deletes
// the backup on success or restores it on failure.
func Dir(prefix string, build func() error) error {
	if err := os.MkdirAll(filepath.Dir(prefix), 0o755); err != nil {
		return fmt.Errorf("prepare parent of %s: %w", prefix, err)
	}
	bak := prefix + ".bak"
	_ = os.RemoveAll(bak)
	hadOld := false
	if _, err := os.Stat(prefix); err == nil {
		if err := os.Rename(prefix, bak); err != nil {
			return fmt.Errorf("move %s aside: %w", prefix, err)
		}
		hadOld = true
	}
	if err := build(); err != nil {
		if rmErr := os.RemoveAll(prefix); rmErr != nil {
			return fmt.Errorf("%w (also failed to remove partial %s: %v)", err, prefix, rmErr)
		}
		if hadOld {
			if restoreErr := os.Rename(bak, prefix); restoreErr != nil {
				return fmt.Errorf("%w (also failed to restore %s: %v)", err, prefix, restoreErr)
			}
		}
		return err
	}
	if err := os.RemoveAll(bak); err != nil {
		return fmt.Errorf("remove backup %s: %w", bak, err)
	}
	return nil
}
