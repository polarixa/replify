package sysx

import (
	"io/fs"
	"syscall"
)

// DiskUsage returns the space of the file system that holds path, from
// statfs(2). On systems other than Linux, macOS and Windows it fails with an
// error matching errors.ErrUnsupported.
func DiskUsage(path string) (Usage, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Usage{}, &fs.PathError{Op: "statfs", Path: path, Err: err}
	}
	unit := uint64(st.Frsize) // Block counts are in fragments.
	if unit == 0 {
		unit = uint64(st.Bsize)
	}
	return Usage{
		Total: st.Blocks * unit,
		Free:  st.Bavail * unit,
		Used:  (st.Blocks - st.Bfree) * unit,
	}, nil
}
