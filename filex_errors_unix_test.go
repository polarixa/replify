//go:build !windows

package replify

import "syscall"

func platformErrorCases() map[string]errorCase {
	return map[string]errorCase{
		"syscall.EACCES":       {syscall.EACCES, 403, ReasonCodePermissionDenied, CategoryAuthorization},
		"syscall.EPERM":        {syscall.EPERM, 403, ReasonCodePermissionDenied, CategoryAuthorization},
		"syscall.EROFS":        {syscall.EROFS, 403, ReasonCodeOperationForbidden, CategoryAuthorization},
		"syscall.ENOTEMPTY":    {syscall.ENOTEMPTY, 409, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency},
		"syscall.EBUSY":        {syscall.EBUSY, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency},
		"syscall.ETXTBSY":      {syscall.ETXTBSY, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency},
		"syscall.ENAMETOOLONG": {syscall.ENAMETOOLONG, 400, ReasonCodeFilenameTooLong, CategoryValidation},
		"syscall.EINVAL":       {syscall.EINVAL, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"syscall.EISDIR":       {syscall.EISDIR, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"syscall.ENOTDIR":      {syscall.ENOTDIR, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"syscall.ENOSPC":       {syscall.ENOSPC, 507, ReasonCodeStorageQuotaExceeded, CategorySystem},
		"syscall.EDQUOT":       {syscall.EDQUOT, 507, ReasonCodeStorageQuotaExceeded, CategorySystem},
		"syscall.EMFILE":       {syscall.EMFILE, 503, ReasonCodeStorageUnavailable, CategorySystem},
		"syscall.ENFILE":       {syscall.ENFILE, 503, ReasonCodeStorageUnavailable, CategorySystem},
	}
}
