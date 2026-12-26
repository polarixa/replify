//go:build windows

package replify

import "syscall"

func platformErrorCases() map[string]errorCase {
	return map[string]errorCase{
		"syscall.ERROR_ACCESS_DENIED": {syscall.ERROR_ACCESS_DENIED, 403, ReasonCodePermissionDenied, CategoryAuthorization},
		"errWriteProtect":             {errWriteProtect, 403, ReasonCodeOperationForbidden, CategoryAuthorization},
		"errDirNotEmpty":              {errDirNotEmpty, 409, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency},
		"errSharingViolation":         {errSharingViolation, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency},
		"errLockViolation":            {errLockViolation, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency},
		"errBusy":                     {errBusy, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency},
		"errFilenameExcedRange":       {errFilenameExcedRange, 400, ReasonCodeFilenameTooLong, CategoryValidation},
		"errInvalidParameter":         {errInvalidParameter, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"errInvalidName":              {errInvalidName, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"errDirectory":                {errDirectory, 400, ReasonCodeInvalidRequest, CategoryValidation},
		"errDiskFull":                 {errDiskFull, 507, ReasonCodeStorageQuotaExceeded, CategorySystem},
		"errHandleDiskFull":           {errHandleDiskFull, 507, ReasonCodeStorageQuotaExceeded, CategorySystem},
		"errDiskQuotaExceeded":        {errDiskQuotaExceeded, 507, ReasonCodeStorageQuotaExceeded, CategorySystem},
		"errTooManyOpenFiles":         {errTooManyOpenFiles, 503, ReasonCodeStorageUnavailable, CategorySystem},
	}
}
