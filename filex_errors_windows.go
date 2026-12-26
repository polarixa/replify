//go:build windows

package replify

import (
	"errors"
	"syscall"
)

// Windows system error codes that package syscall does not name.
const (
	errTooManyOpenFiles   = syscall.Errno(4)
	errWriteProtect       = syscall.Errno(19)
	errSharingViolation   = syscall.Errno(32)
	errLockViolation      = syscall.Errno(33)
	errHandleDiskFull     = syscall.Errno(39)
	errInvalidParameter   = syscall.Errno(87)
	errDiskFull           = syscall.Errno(112)
	errInvalidName        = syscall.Errno(123)
	errDirNotEmpty        = syscall.Errno(145)
	errBusy               = syscall.Errno(170)
	errFilenameExcedRange = syscall.Errno(206)
	errDirectory          = syscall.Errno(267)
	errDiskQuotaExceeded  = syscall.Errno(1295)
)

// isReadOnlyFS reports whether err is due to a read-only file system or
// write-protected medium. It matches wrapped errors.
func isReadOnlyFS(err error) bool {
	return isErrno(err, errWriteProtect, syscall.EROFS)
}

// isDirNotEmpty reports whether err is due to a directory that is not empty.
// It matches wrapped errors.
func isDirNotEmpty(err error) bool {
	return isErrno(err, errDirNotEmpty, syscall.ENOTEMPTY)
}

// isFileBusy reports whether err is due to a file that is busy, shared or
// locked by another process. It matches wrapped errors.
func isFileBusy(err error) bool {
	return isErrno(err, errSharingViolation, errLockViolation, errBusy, syscall.EBUSY)
}

// isNameTooLong reports whether err is due to a name or path that is too
// long. It matches wrapped errors.
func isNameTooLong(err error) bool {
	return isErrno(err, errFilenameExcedRange, syscall.ENAMETOOLONG)
}

// isInvalidRequest reports whether err is due to an invalid argument or
// name, or the wrong file type, such as a directory where a file is needed.
// It matches wrapped errors.
func isInvalidRequest(err error) bool {
	return isErrno(err, errInvalidParameter, errInvalidName, errDirectory, syscall.EINVAL, syscall.EISDIR, syscall.ENOTDIR)
}

// isStorageFull reports whether err is due to a full disk or an exceeded
// quota. It matches wrapped errors.
func isStorageFull(err error) bool {
	return isErrno(err, errDiskFull, errHandleDiskFull, errDiskQuotaExceeded, syscall.ENOSPC)
}

// isTooManyOpenFiles reports whether err is due to an exhausted file handle
// limit of the process. It matches wrapped errors.
func isTooManyOpenFiles(err error) bool {
	return isErrno(err, errTooManyOpenFiles, syscall.EMFILE)
}

// isErrno reports whether any error in the tree of err is one of codes.
func isErrno(err error, codes ...syscall.Errno) bool {
	for _, code := range codes {
		if errors.Is(err, code) {
			return true
		}
	}
	return false
}
