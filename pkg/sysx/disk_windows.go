package sysx

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Package syscall does not declare GetDiskFreeSpaceEx.
var procGetDiskFreeSpaceExW = modkernel32.NewProc("GetDiskFreeSpaceExW")

// DiskUsage returns the space of the volume that holds path, from
// GetDiskFreeSpaceEx. Free and Total reflect the quota of the caller.
func DiskUsage(path string) (Usage, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Usage{}, err
	}
	dir := path
	if !info.IsDir() { // The call accepts directories only.
		dir = filepath.Dir(path)
	}
	name, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return Usage{}, &fs.PathError{Op: "diskusage", Path: path, Err: err}
	}
	var available, total, free uint64
	r1, _, err := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&available)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if r1 == 0 {
		return Usage{}, &fs.PathError{Op: "GetDiskFreeSpaceEx", Path: path, Err: err}
	}
	return Usage{Total: total, Free: available, Used: total - min(free, total)}, nil
}
