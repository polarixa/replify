package sysx

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrUnsafePath reports a name that is not a plain relative path. It
	// matches fs.ErrInvalid with errors.Is.
	ErrUnsafePath = fmt.Errorf("sysx: unsafe path: %w", fs.ErrInvalid)

	// ErrPathEscape reports a path that leads out of its base directory, for
	// example through a symbolic link. It matches fs.ErrPermission with
	// errors.Is.
	ErrPathEscape = fmt.Errorf("sysx: path escapes base directory: %w", fs.ErrPermission)
)

// SafeJoin joins name to base and returns the cleaned result. It fails with
// [ErrUnsafePath] if base is empty, or if name is empty, absolute, not local
// as defined by filepath.IsLocal, or contains a ".." element or a NUL byte.
//
// The check is lexical only: the file system is not consulted, so a symbolic
// link below base can still lead outside it. Use [OpenRoot] to open files.
//
// Parameters:
//   - `base`: the trusted directory.
//   - `name`: the untrusted relative name.
//
// Returns:
//
// The joined path, or an empty string and an error.
func SafeJoin(base, name string) (string, error) {
	if base == "" || strings.ContainsRune(name, 0) || !filepath.IsLocal(name) ||
		slices.Contains(strings.Split(filepath.ToSlash(name), "/"), "..") {
		return "", ErrUnsafePath
	}
	return filepath.Join(base, name), nil
}

// OpenRoot opens the directory base with os.OpenRoot. The caller must close
// the result.
//
// The protection of os.Root depends on the Go release used to build the
// program. In Go 1.24.0 a symbolic link below the root can be used to read
// and write outside it, and some names cause a panic. Later releases fix
// this, but not necessarily every case. replify.FS.OpenRoot adds its own
// checks.
//
// Parameters:
//   - `base`: the directory that bounds all access.
//
// Returns:
//
// The root, or an error if base cannot be opened as a directory.
func OpenRoot(base string) (*os.Root, error) {
	return os.OpenRoot(base)
}
