package sysx

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var (
	// ErrQuotaExceeded reports a write that would make a directory larger than
	// its quota.
	ErrQuotaExceeded = errors.New("sysx: directory quota exceeded")

	// ErrETagMismatch reports that a file no longer has the expected ETag.
	ErrETagMismatch = errors.New("sysx: etag mismatch")
)

// PutCAS stores data in the content-addressed store at dir and returns its
// path relative to dir, "<first 2 hex digits>/<other 62>" of the SHA-256 of
// data, separated by "/".
//
// Content that is already stored is not written again, and its file is not
// touched. It is not verified either: use [VerifyFile] to detect damage. New
// content is written with [AtomicWriteBytes], so readers never see part of it,
// and dir is created if needed.
//
// Parameters:
//   - `dir`: the root of the store; it must not be empty.
//   - `data`: the content to store.
//
// Returns:
//
// The relative path, or "" and an error. It matches fs.ErrInvalid if dir is
// empty, and fs.ErrExist if something other than a regular file is where the
// content belongs.
func PutCAS(dir string, data []byte) (string, error) {
	if dir == "" {
		return "", &fs.PathError{Op: "put", Path: dir, Err: fs.ErrInvalid}
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	name := path.Join(digest[:2], digest[2:])
	target := filepath.Join(dir, filepath.FromSlash(name))

	info, err := os.Lstat(target)
	switch {
	case err == nil && info.Mode().IsRegular():
		return name, nil
	case err == nil:
		return "", &fs.PathError{Op: "put", Path: target, Err: fs.ErrExist}
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	if err := AtomicWriteBytes(target, data); err != nil {
		return "", err
	}
	return name, nil
}

// VerifyFile reports whether the SHA-256 of the file at path equals
// expectedHex, ignoring the case of the hex digits. The file is streamed.
//
// Parameters:
//   - `path`: the file to check.
//   - `expectedHex`: the expected digest in hex.
//
// Returns:
//
// false with a nil error if the content differs, also if expectedHex is not a
// SHA-256 digest at all. An error is returned only if the file cannot be read.
func VerifyFile(path, expectedHex string) (bool, error) {
	digest, err := FileSHA256(path)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(digest, expectedHex), nil
}

// WriteWithQuota creates or replaces the file name below dir with data, unless
// the size of dir ([DirSize]) plus len(data) exceeds maxDirBytes. The size of a
// file being replaced still counts, so replacing needs room for both.
//
// name is checked with [SafeJoin], and a symbolic link at name or on the way to
// it is refused. Missing parent directories below dir are created, and the
// write is atomic.
//
// The quota is NOT a hard limit. The size is checked first and the file is
// written afterwards (time of check to time of use), so writers running at the
// same time can each pass the check and together exceed it. The same window
// lets another process replace a directory with a link. For a strict limit,
// serialize all writers, for example with [WithFileLock] on a lock file, or
// use a file system quota. Measuring dir also walks the whole tree on every
// call.
//
// Parameters:
//   - `dir`: the existing directory that the quota applies to.
//   - `name`: the untrusted relative file name.
//   - `data`: the content.
//   - `maxDirBytes`: the quota in bytes; it must not be negative.
//
// Returns:
//
// nil on success, and otherwise an error with nothing written:
// [ErrQuotaExceeded] over the quota, [ErrUnsafePath] for a bad name,
// [ErrPathEscape] for a link, fs.ErrNotExist if dir is missing and
// fs.ErrInvalid for a negative quota or a dir that is not a directory.
func WriteWithQuota(dir, name string, data []byte, maxDirBytes int64) error {
	if maxDirBytes < 0 {
		return &fs.PathError{Op: "write", Path: dir, Err: fs.ErrInvalid}
	}
	target, err := SafeJoin(dir, name)
	if err != nil {
		return err
	}
	if target == filepath.Clean(dir) {
		return ErrUnsafePath
	}
	size, err := DirSize(dir)
	if err != nil {
		return err
	}
	if size > maxDirBytes || int64(len(data)) > maxDirBytes-size {
		return &fs.PathError{Op: "write", Path: target, Err: ErrQuotaExceeded}
	}
	if err := rejectLinks(dir, filepath.Clean(name)); err != nil {
		return err
	}
	return AtomicWriteBytes(target, data)
}

// WriteIfMatch replaces the file at path with data only if its [FileETag]
// equals etag exactly. Weak tags ("W/...") and "*" never match.
//
// The check is ADVISORY, not a compare-and-swap. The file can change between
// the check and the write, and that change is then lost. It protects against
// stale clients, not against concurrent writers: serialize those, for example
// with a lock held around the call. The ETag is made of size and modification
// time, so a change that keeps both is not detected.
//
// The write is atomic and keeps the permission bits. A symbolic link at path is
// checked through its target but replaced by a regular file.
//
// Parameters:
//   - `path`: the existing file to replace.
//   - `data`: the new content.
//   - `etag`: the tag the caller last saw, quotes included.
//
// Returns:
//
// nil on success, and otherwise an error with the file unchanged: one matching
// fs.ErrNotExist if the file is missing, [ErrETagMismatch] if the tag differs,
// or the file system error.
func WriteIfMatch(path string, data []byte, etag string) error {
	current, err := FileETag(path)
	if err != nil {
		return err
	}
	if current != etag {
		return &fs.PathError{Op: "write", Path: path, Err: ErrETagMismatch}
	}
	return AtomicWriteBytes(path, data)
}
