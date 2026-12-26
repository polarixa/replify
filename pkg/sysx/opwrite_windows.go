//go:build windows

package sysx

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const movefileReplaceExisting = 0x1

// renameReplace renames src to dst, replacing dst if it already exists.
// On Windows, os.Rename cannot atomically replace an existing file; this
// implementation calls MoveFileEx with MOVEFILE_REPLACE_EXISTING which is
// the idiomatic Windows equivalent of POSIX rename(2).
func renameReplace(src, dst string) error {
	srcUTF16, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return fmt.Errorf("sysx: renameReplace: encode src %q: %w", src, err)
	}
	dstUTF16, err := syscall.UTF16PtrFromString(dst)
	if err != nil {
		return fmt.Errorf("sysx: renameReplace: encode dst %q: %w", dst, err)
	}
	r, _, e := procMoveFileExW.Call(
		uintptr(unsafe.Pointer(srcUTF16)),
		uintptr(unsafe.Pointer(dstUTF16)),
		movefileReplaceExisting,
	)
	if r == 0 {
		if e != nil && e != syscall.Errno(0) {
			return &os.PathError{Op: "MoveFileEx", Path: dst, Err: e}
		}
		return fmt.Errorf("sysx: renameReplace: MoveFileEx %q -> %q failed", src, dst)
	}
	return nil
}

// openNoFollow is zero: Windows has no equivalent open flag, so links are
// rejected by the Lstat check made before opening.
const openNoFollow = 0

// errNotSameDevice is the Windows ERROR_NOT_SAME_DEVICE code.
const errNotSameDevice = syscall.Errno(17)

// isCrossDevice reports whether a rename failed because the two paths are on
// different volumes.
func isCrossDevice(err error) bool {
	return errors.Is(err, errNotSameDevice)
}

// lockedOpenFlags returns the flags used to open a file that is truncated
// only after it has been locked. A handle opened for appending cannot be
// truncated on Windows, so O_APPEND is dropped as well; the holder of the
// exclusive lock still writes sequentially into the emptied file.
func lockedOpenFlags(flags int) int {
	return flags &^ (os.O_TRUNC | os.O_APPEND)
}

// syncDir does nothing: Windows cannot sync a directory handle.
func syncDir(string) error {
	return nil
}
