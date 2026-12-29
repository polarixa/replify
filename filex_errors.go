package replify

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/polarixa/replify/pkg/sysx"
)

// fsClass describes how a file system error is reported.
type fsClass struct {
	header   *header
	code     ReasonCode
	category ReasonCategory
	message  string // fixed text that is safe to send to a client
}

// classifyFS is the single mapping from a file system error to a response.
// It matches with errors.Is, so wrapped errors are recognized, and returns
// the first match; an error that matches nothing, including nil, is an
// internal error.
//
// The order matters where one error matches several cases: a "directory not
// empty" error also matches fs.ErrExist, so it is tested first.
func classifyFS(err error) fsClass {
	switch {
	case isReadOnlyFS(err):
		return fsClass{Forbidden, ReasonCodeOperationForbidden, CategoryAuthorization, "file system is read-only"}
	case isDirNotEmpty(err): // Before fs.ErrExist, which a "directory not empty" error also matches.
		return fsClass{Conflict, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency, "directory is not empty"}
	case isFileBusy(err) || errors.Is(err, sysx.ErrLocked):
		return fsClass{Locked, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency, "file is in use or locked"}
	case errors.Is(err, context.Canceled):
		return fsClass{ClientClosedRequest, ReasonCodeJobCancelled, CategorySystem, "operation was cancelled"}
	case errors.Is(err, context.DeadlineExceeded):
		return fsClass{RequestTimeout, ReasonCodeRequestTimeout, CategorySystem, "operation timed out"}
	case errors.Is(err, fs.ErrPermission):
		return fsClass{Forbidden, ReasonCodePermissionDenied, CategoryAuthorization, "permission denied"}
	case errors.Is(err, fs.ErrNotExist):
		return fsClass{NotFound, ReasonCodeFileNotFound, CategoryResourceLifecycle, "file not found"}
	case errors.Is(err, fs.ErrExist):
		return fsClass{Conflict, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle, "file already exists"}
	case isNameTooLong(err):
		return fsClass{BadRequest, ReasonCodeFilenameTooLong, CategoryValidation, "file name is too long"}
	case errors.Is(err, fs.ErrInvalid) || errors.Is(err, filepath.ErrBadPattern) ||
		errors.Is(err, ErrNilResource) || isInvalidRequest(err):
		return fsClass{BadRequest, ReasonCodeInvalidRequest, CategoryValidation, "invalid file system request"}
	case errors.Is(err, sysx.ErrFileTooLarge):
		return fsClass{RequestEntityTooLarge, ReasonCodeFileTooLarge, CategoryValidation, "file is too large"}
	case errors.Is(err, sysx.ErrETagMismatch):
		return fsClass{PreconditionFailed, ReasonCodeResourceVersionConflict, CategoryConcurrencyIdempotency, "file has changed"}
	case errors.Is(err, sysx.ErrQuotaExceeded):
		return fsClass{InsufficientStorage, ReasonCodeStorageQuotaExceeded, CategoryFileUpload, "storage quota exceeded"}
	case errors.Is(err, sysx.ErrChunksIncomplete):
		return fsClass{Conflict, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency, "upload is incomplete"}
	case errors.Is(err, errors.ErrUnsupported):
		return fsClass{NotImplemented, ReasonCodeNotImplemented, CategorySystem, "operation is not supported"}
	case isStorageFull(err):
		return fsClass{InsufficientStorage, ReasonCodeStorageQuotaExceeded, CategorySystem, "insufficient storage"}
	case isTooManyOpenFiles(err):
		return fsClass{ServiceUnavailable, ReasonCodeStorageUnavailable, CategorySystem, "too many open files"}
	default:
		return fsClass{InternalServerError, ReasonCodeInternalError, CategorySystem, "file system operation failed"}
	}
}
