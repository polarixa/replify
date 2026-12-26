//go:build !windows

package sysx

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// renameReplace renames src to dst, replacing dst atomically if it exists.
// On POSIX systems (Linux, macOS), os.Rename already provides this guarantee.
func renameReplace(src, dst string) error {
	return os.Rename(src, dst)
}

// openNoFollow makes opening a symbolic link fail instead of following it.
const openNoFollow = syscall.O_NOFOLLOW

// isCrossDevice reports whether a rename failed because the two paths are on
// different devices.
func isCrossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}

// lockedOpenFlags returns the flags used to open a file that is truncated
// only after it has been locked.
func lockedOpenFlags(flags int) int {
	return flags &^ os.O_TRUNC
}

// syncDir flushes the directory entries of dir to disk. Directories that
// cannot be opened for reading, and file systems that do not support syncing a
// directory, are not treated as errors.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return err
	}
	err = d.Sync()
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		err = nil
	}
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}
