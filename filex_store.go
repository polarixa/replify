package replify

import (
	"io/fs"

	"github.com/polarixa/replify/pkg/sysx"
)

var (
	// ErrQuotaExceeded is matched by the response of
	// [FileSystem.WriteWithQuota] over the quota.
	ErrQuotaExceeded = sysx.ErrQuotaExceeded

	// ErrETagMismatch is matched by the response of [FileSystem.WriteIfMatch]
	// for a stale ETag.
	ErrETagMismatch = sysx.ErrETagMismatch
)

// PutCAS stores data under its SHA-256 in dir and returns the relative path,
// as sysx.PutCAS does. Stored content is not written again. It returns "" on
// failure.
func (FileSystem) PutCAS(dir string, data []byte) (string, *wrapper) {
	v, err := sysx.PutCAS(dir, data)
	return v, fsAck("PutCAS", err)
}

// VerifyFile reports whether the file has the SHA-256 expectedHex.
//
// Unlike [FileSystem.FilesEqual], a mismatch is a failure: false with 400,
// matching fs.ErrInvalid. A file that cannot be read fails with its own status,
// such as 404.
func (FileSystem) VerifyFile(path, expectedHex string) (bool, *wrapper) {
	ok, err := sysx.VerifyFile(path, expectedHex)
	if err == nil && !ok {
		err = &fs.PathError{Op: "verify", Path: path, Err: fs.ErrInvalid}
	}
	return ok, fsAck("VerifyFile", err)
}

// WriteWithQuota writes name below dir unless that would exceed maxDirBytes, as
// sysx.WriteWithQuota does. Over the quota it fails with 507 and
// [ErrQuotaExceeded], an unsafe name with 400 and a symbolic link with 403. The
// quota can be exceeded by concurrent writers.
func (FileSystem) WriteWithQuota(dir, name string, data []byte, maxDirBytes int64) (bool, *wrapper) {
	return fsAckb("WriteWithQuota", sysx.WriteWithQuota(dir, name, data, maxDirBytes))
}

// WriteIfMatch replaces the file if its ETag is etag, as sysx.WriteIfMatch
// does. A stale etag fails with 412 and [ErrETagMismatch], a missing file with
// 404. The check is advisory: it is not atomic with the write.
func (FileSystem) WriteIfMatch(path string, data []byte, etag string) (bool, *wrapper) {
	return fsAckb("WriteIfMatch", sysx.WriteIfMatch(path, data, etag))
}
