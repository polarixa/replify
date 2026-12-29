//go:build windows

package sysx

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockfileExclusiveLock   = 2
	lockfileFailImmediately = 1

	// errorLockViolation is the Windows ERROR_LOCK_VIOLATION code.
	errorLockViolation = syscall.Errno(33)
)

var (
	modkernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modkernel32.NewProc("LockFileEx")
	procUnlockFileEx = modkernel32.NewProc("UnlockFileEx")
	procMoveFileExW  = modkernel32.NewProc("MoveFileExW")
)

// lockFile applies an advisory lock to the given file handle.
// On Windows, it uses LockFileEx to provide exclusive or shared access
// for the entire file.
func lockFile(f *os.File, isWrite bool) error {
	return lockFileEx(f, isWrite, 0)
}

// tryLockFile is lockFile without waiting. It returns [ErrLocked] if another
// handle holds a conflicting lock.
func tryLockFile(f *os.File, isWrite bool) error {
	err := lockFileEx(f, isWrite, lockfileFailImmediately)
	if errors.Is(err, errorLockViolation) {
		return ErrLocked
	}
	return err
}

// lockFileEx locks the entire file with the extra LockFileEx flags.
func lockFileEx(f *os.File, isWrite bool, flags uint32) error {
	if isWrite {
		flags |= lockfileExclusiveLock
	}

	// We use 0xffffffff for both Low and High parts to mean "infinity"
	// (entire file) or just very large.
	ol := new(syscall.Overlapped)
	r1, _, err := procLockFileEx.Call(
		f.Fd(),
		uintptr(flags),
		0,
		uintptr(0xffffffff),
		uintptr(0xffffffff),
		uintptr(unsafe.Pointer(ol)),
	)
	if r1 == 0 {
		// err is always a syscall.Errno after a Call; compare directly
		// instead of relying on the locale-dependent Error() string.
		if err != syscall.Errno(0) {
			return err
		}
		return syscall.EINVAL
	}
	return nil
}

// unlockFile releases the advisory lock on the given file handle.
func unlockFile(f *os.File) error {
	ol := new(syscall.Overlapped)
	r1, _, err := procUnlockFileEx.Call(
		f.Fd(),
		0,
		uintptr(0xffffffff),
		uintptr(0xffffffff),
		uintptr(unsafe.Pointer(ol)),
	)
	if r1 == 0 {
		if err != syscall.Errno(0) {
			return err
		}
		return syscall.EINVAL
	}
	return nil
}
