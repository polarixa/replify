//go:build windows

package sysx

import "io/fs"

// Chown is not supported on Windows: it changes nothing and returns an
// *fs.PathError wrapping [ErrChownUnsupported].
func Chown(path string, uid, gid int) error {
	return &fs.PathError{Op: "chown", Path: path, Err: ErrChownUnsupported}
}
