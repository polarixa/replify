//go:build !windows

package sysx

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// swapLink atomically replaces link with a symbolic link to target.
func swapLink(link, target string) error {
	// The random name cannot collide in practice; os.Symlink fails if it does.
	temp := filepath.Join(filepath.Dir(link), ".swap-"+rand.Text())
	if err := os.Symlink(target, temp); err != nil {
		return err
	}
	if err := os.Rename(temp, link); err != nil {
		if removeErr := os.Remove(temp); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			return errors.Join(err, removeErr)
		}
		return err
	}
	return nil
}
