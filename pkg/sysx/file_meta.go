package sysx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrChownUnsupported is returned by [Chown] on Windows, where files have no
// numeric owner or group. It matches errors.ErrUnsupported with errors.Is.
var ErrChownUnsupported = fmt.Errorf("sysx: changing the owner is not supported on this system: %w", errors.ErrUnsupported)

// Chmod is os.Chmod: it changes the mode of path, following symbolic links.
// On Windows only the owner's write bit (0o200) has an effect.
func Chmod(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}

// Chtimes is os.Chtimes: it sets the access and modification times of path,
// following symbolic links. A zero time.Time leaves that time unchanged.
func Chtimes(path string, atime, mtime time.Time) error {
	return os.Chtimes(path, atime, mtime)
}

// CreateSymlink is os.Symlink: it creates link pointing to target. The target
// is stored as given, need not exist, and if relative is resolved from the
// directory of link. An existing link is not replaced. Windows may require
// extra rights.
func CreateSymlink(target, link string) error {
	return os.Symlink(target, link)
}

// ReadLink is os.Readlink: it returns the target stored in the symbolic link
// at path, without resolving it.
func ReadLink(path string) (string, error) {
	return os.Readlink(path)
}

// EvalSymlinks is filepath.EvalSymlinks: it returns path with all symbolic
// links resolved. It fails if any element does not exist, so also for a
// dangling link. The result does not confine path to any directory.
func EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
