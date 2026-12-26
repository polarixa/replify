//go:build !windows

package replify

import (
	"errors"
	"syscall"
)

// isReadOnlyFS reports whether err is due to a read-only file system
// (EROFS). It matches wrapped errors.
func isReadOnlyFS(err error) bool {
	return isErrno(err, syscall.EROFS)
}

// isDirNotEmpty reports whether err is due to a directory that is not empty.
// It matches wrapped errors.
func isDirNotEmpty(err error) bool {
	return isErrno(err, syscall.ENOTEMPTY)
}

// isFileBusy reports whether err is due to a file that is busy (EBUSY) or
// being executed (ETXTBSY). It matches wrapped errors.
func isFileBusy(err error) bool {
	return isErrno(err, syscall.EBUSY, syscall.ETXTBSY)
}

// isNameTooLong reports whether err is due to a name or path that is too
// long. It matches wrapped errors.
func isNameTooLong(err error) bool {
	return isErrno(err, syscall.ENAMETOOLONG)
}

// isInvalidRequest reports whether err is due to an invalid argument or
// name, or the wrong file type, such as a directory where a file is needed.
// It matches wrapped errors.
func isInvalidRequest(err error) bool {
	return isErrno(err, syscall.EINVAL, syscall.EISDIR, syscall.ENOTDIR)
}

// isStorageFull reports whether err is due to a full disk or an exceeded
// quota. It matches wrapped errors.
func isStorageFull(err error) bool {
	return isErrno(err, syscall.ENOSPC, syscall.EDQUOT)
}

// isTooManyOpenFiles reports whether err is due to an exhausted file
// descriptor limit, of the process (EMFILE) or the system (ENFILE). It
// matches wrapped errors.
func isTooManyOpenFiles(err error) bool {
	return isErrno(err, syscall.EMFILE, syscall.ENFILE)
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
