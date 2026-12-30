//go:build windows

package sysx

import (
	"errors"
	"io/fs"
	"os"
)

// swapLink replaces link with a symbolic link to target. It is NOT atomic.
func swapLink(link, target string) error {
	old, err := os.Readlink(link)
	if errors.Is(err, fs.ErrNotExist) {
		return os.Symlink(target, link)
	}
	if err != nil {
		return err
	}
	if err := os.Remove(link); err != nil {
		return err
	}
	if err := os.Symlink(target, link); err != nil {
		return errors.Join(err, os.Symlink(old, link))
	}
	return nil
}
