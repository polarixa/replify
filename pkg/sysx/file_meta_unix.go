//go:build !windows

package sysx

import "os"

// Chown is os.Chown: it changes the numeric owner and group of path,
// following symbolic links. An id of -1 is left unchanged. Changing the owner
// usually needs privileges.
//
// On Windows it always fails with [ErrChownUnsupported].
func Chown(path string, uid, gid int) error {
	return os.Chown(path, uid, gid)
}
