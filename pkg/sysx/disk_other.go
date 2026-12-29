//go:build !linux && !darwin && !windows

package sysx

import (
	"errors"
	"io/fs"
)

// DiskUsage is not supported on this system and fails with an error matching
// errors.ErrUnsupported.
func DiskUsage(path string) (Usage, error) {
	return Usage{}, &fs.PathError{Op: "diskusage", Path: path, Err: errors.ErrUnsupported}
}
