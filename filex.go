package replify

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"

	"github.com/polarixa/replify/pkg/strutil"
	"github.com/polarixa/replify/pkg/sysx"
)

// File-backed types of the file system API. They are aliases, so their Read,
// Write, Seek, Close and With* methods are unchanged. Their other fallible
// methods are available on [FS] as <Type><Method>, for example
// [FileSystem.ResourceCopyTo].
type (
	// TempFile is a temporary file that is removed on Close.
	TempFile = sysx.TempFile

	// Resource is a named, seekable payload held in memory or on disk.
	Resource = sysx.Resource

	// SafeFileWriter serializes the writes made through one value. Separate
	// writers for the same file are not coordinated.
	SafeFileWriter = sysx.SafeFileWriter

	// FileOpenFlags is a type-safe combination of open flags.
	FileOpenFlags = sysx.FileOpenFlags

	// MemBlob is an in-memory [ReadSeekCloser].
	MemBlob = sysx.MemBlob

	// ReadSeekCloser is the content of a [Resource].
	ReadSeekCloser = sysx.ReadSeekCloser
)

// Open flags for [FileSystem.OpenFile] and [FileSystem.AtomicOpenFile].
const (
	// os.O_CREATE | os.O_WRONLY | os.O_APPEND
	//
	// Flag for opening a file for writing with append mode and creating it if it doesn't exist.
	CWA = sysx.CWA

	// os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	//
	// Flag for opening a file for writing with truncate mode and creating it if it doesn't exist.
	CWT = sysx.CWT

	// os.O_CREATE | os.O_WRONLY
	//
	// Flag for opening a file for writing and creating it if it doesn't exist.
	CW = sysx.CW

	// os.O_APPEND | os.O_WRONLY
	//
	// Flag for opening a file for writing with append mode.
	AW = sysx.AW

	// os.O_TRUNC | os.O_WRONLY
	//
	// Flag for opening a file for writing with truncate mode.
	TW = sysx.TW

	// os.O_RDONLY
	//
	// Flag for opening a file for reading only.
	RO = sysx.RO

	// os.O_RDWR
	//
	// Flag for opening a file for reading and writing.
	RW = sysx.RW

	// os.O_RDWR | os.O_CREATE
	//
	// Flag for opening a file for reading and writing and creating it if it doesn't exist.
	CRW = sysx.CRW

	// os.O_RDWR | os.O_CREATE | os.O_TRUNC
	//
	// Flag for opening a file for reading and writing with truncate mode and creating it if it doesn't exist.
	CRWT = sysx.CRWT

	// os.O_RDWR | os.O_APPEND
	//
	// Flag for opening a file for reading and writing with append mode.
	ARW = sysx.ARW

	// os.O_RDWR | os.O_APPEND | os.O_TRUNC
	//
	// Flag for opening a file for reading and writing with append and truncate mode and creating it if it doesn't exist.
	TARW = sysx.TARW

	// os.O_RDWR | os.O_TRUNC
	//
	// Flag for opening a file for reading and writing with truncate mode.
	TRW = sysx.TRW

	// os.O_RDWR | os.O_CREATE | os.O_APPEND
	//
	// Flag for opening a file for reading and writing with append mode and creating it if it doesn't exist.
	CRWA = sysx.CRWA
)

// Media types used by [Resource].
const (
	MimeOctetStream = sysx.MimeOctetStream
	MimeText        = sysx.MimeText
	MimeCSV         = sysx.MimeCSV
	MimeJSON        = sysx.MimeJSON
	MimeXML         = sysx.MimeXML
	MimeHTML        = sysx.MimeHTML
	MimePDF         = sysx.MimePDF
	MimeZIP         = sysx.MimeZIP
	MimeGZIP        = sysx.MimeGZIP
	MimeSQL         = sysx.MimeSQL
)

// DefaultSpillThreshold is the number of bytes [FileSystem.ResourceFromReader]
// keeps in memory before it spills to a temporary file.
const DefaultSpillThreshold = sysx.DefaultSpillThreshold

// ErrNilResource reports a nil file-backed value or a missing argument.
var ErrNilResource = sysx.ErrNilResource

// FileSystem is the namespace of the file system operations. It has no state
// and is safe for concurrent use; use the [FS] value.
//
// Every method returns its result together with a non-nil response:
//
//   - On success the response has status 200 and no reason.
//   - On failure it has the status, reason code and category of the error, and
//     the result holds whatever was produced before the failure.
//   - A predicate that answers false, and a derived path or name that is empty
//     where that is not meaningful, are failures too. The exception is
//     [FileSystem.FilesEqual].
//
// Test for failure with w.IsError(), and call w.ReplyPtr() where a [*R] is
// needed. errors.Is and errors.As work on the response: errors.Is(w,
// fs.ErrNotExist). The response is itself an error value even on success, so
// never compare it to nil to detect failure. Error text can contain file
// system paths, so it is never serialized: the response holds a fixed message.
// w.Cause and w.Error return only the root cause, such as "permission denied";
// server code gets the path through errors.As with an *fs.PathError or
// *os.LinkError.
//
// Methods of FileSystem that take a path do not restrict it to a base
// directory: "..", absolute paths and symbolic links are followed. For
// untrusted names use [FileSystem.OpenRoot].
//
// Permissions of new files and directories differ between methods and are
// stated where they matter. Unless a method says otherwise, the umask
// applies. Choose a narrower mode for sensitive data.
type FileSystem struct{}

// FS is the file system API: replify.FS.ReadString(path).
var FS FileSystem

// PathSplit is the result of [FileSystem.SplitPath].
type PathSplit struct {
	Dir  string // directory, including the trailing separator
	File string // last element
}

// fsOK returns a new successful response. It is not pooled or shared,
// because callers may retain and modify it.
func fsOK() *wrapper {
	w := New().OK()
	return w
}

// fsFail returns the response for the failed operation op, classified by
// [classifyFS]. err must not be nil. The error is kept for server code; the
// serialized message and issue never contain its text, which holds file
// system paths.
func fsFail(op string, err error) *wrapper {
	class := classifyFS(err)
	w := New().
		WithHeader(class.header).
		WithMessagef("%s: %s", op, class.message).
		WithReasonCode(class.code).
		WithReasonCategory(class.category)
	w.errors = NewErrorAck(err)

	// Set the issue here: the automatic one would copy the error text.
	fingerprint := NewFingerprint(string(class.code), fmt.Sprintf("replify.FS.%s", op), "filex.go", 0)
	w.issue = newIssue().
		WithID(NewIssueID()).
		WithFingerprint(fingerprint).
		WithMessage(class.message)
	w.autoAdjust()
	return w
}

// fsAck returns the response for the outcome of the operation op: [fsOK] if
// err is nil, otherwise [fsFail].
func fsAck(op string, err error) *wrapper {
	if err != nil {
		return fsFail(op, err)
	}
	return fsOK()
}

// fsAckb is [fsAck] for operations that only return an error: it also
// reports whether the operation succeeded.
func fsAckb(op string, err error) (bool, *wrapper) {
	return err == nil, fsAck(op, err)
}

// fsCheck returns the answer ok of a predicate about path with a matching
// response. A false answer does not say why, so path is looked up with stat:
// a lookup error (not found, permission denied, ...) is reported as it is,
// and cause is reported when the lookup succeeds. A true answer costs no
// lookup.
func fsCheck(op, path string, ok bool, stat func(string) (os.FileInfo, error), cause error) (bool, *wrapper) {
	if ok {
		return true, fsOK()
	}
	if _, err := stat(path); err != nil {
		return false, fsFail(op, err)
	}
	return false, fsFail(op, &fs.PathError{Op: op, Path: path, Err: cause})
}

// fsValue returns value with a successful response, or with an invalid
// request response if value is empty.
func fsValue(op, value string) (string, *wrapper) {
	if value == "" {
		return value, fsFail(op, fs.ErrInvalid)
	}
	return value, fsOK()
}

// FileExists reports whether anything exists at path, following symbolic
// links. A false answer comes with the reason the lookup failed, usually
// 404.
func (FileSystem) FileExists(path string) (bool, *wrapper) {
	return fsCheck("FileExists", path, sysx.FileExists(path), os.Stat, fs.ErrNotExist)
}

// DirExists reports whether path is a directory, following symbolic links. A
// false answer is 400 if path is something else, or the lookup error such as
// 404.
func (FileSystem) DirExists(path string) (bool, *wrapper) {
	return fsCheck("DirExists", path, sysx.DirExists(path), os.Stat, fs.ErrInvalid)
}

// IsFile reports whether path is a regular file, following symbolic links. A
// false answer is 400 if path is something else, or the lookup error such as
// 404.
func (FileSystem) IsFile(path string) (bool, *wrapper) {
	return fsCheck("IsFile", path, sysx.IsFile(path), os.Stat, fs.ErrInvalid)
}

// IsDir is [FileSystem.DirExists] under another name.
func (FileSystem) IsDir(path string) (bool, *wrapper) {
	return fsCheck("IsDir", path, sysx.IsDir(path), os.Stat, fs.ErrInvalid)
}

// IsSymlink reports whether path itself is a symbolic link; the link is not
// followed. A false answer is 400 if path is something else, or the lookup
// error such as 404.
func (FileSystem) IsSymlink(path string) (bool, *wrapper) {
	return fsCheck("IsSymlink", path, sysx.IsSymlink(path), os.Lstat, fs.ErrInvalid)
}

// IsExecutable reports whether path looks executable. On Unix it tests only
// the owner's execute bit, not whether this process may run the file. On
// Windows it tests for a regular file with an executable extension,
// including those of PATHEXT.
//
// A false answer for an existing path is 403 on Unix and 400 on Windows. The
// answer is advisory: it can be stale by the time it is used, so perform the
// operation and check its response instead of testing first.
func (FileSystem) IsExecutable(path string) (bool, *wrapper) {
	// Windows decides by file type, other systems by the execute bit.
	cause := fs.ErrPermission
	if sysx.IsWindows() {
		cause = fs.ErrInvalid
	}
	return fsCheck("IsExecutable", path, sysx.IsExecutable(path), os.Stat, cause)
}

// IsReadable reports whether path looks readable. On Unix it tests only the
// owner's read bit, not whether this process may read the file. On Windows
// it opens the file.
//
// A false answer for an existing path is 403. The answer is advisory: it can
// be stale by the time it is used, so perform the operation and check its
// response instead of testing first.
func (FileSystem) IsReadable(path string) (bool, *wrapper) {
	return fsCheck("IsReadable", path, sysx.IsReadable(path), os.Stat, fs.ErrPermission)
}

// IsWritable reports whether path can be opened for writing, by opening it
// without creating or changing it. A directory answers false with 400, a
// missing path with 404. The answer is advisory: it can be stale by the time
// it is used, so perform the operation and check its response instead of
// testing first.
func (FileSystem) IsWritable(path string) (bool, *wrapper) {
	// The same open as sysx.IsWritable, made here to keep its error.
	f, err := sysx.OpenFile(path, FileOpenFlags(os.O_WRONLY), 0)
	if err != nil {
		return false, fsFail("IsWritable", err)
	}
	// Nothing was written, so a close error does not change the answer.
	_ = f.Close()
	return true, fsOK()
}

// IsBinary reports whether a NUL byte occurs in the first 8 KiB read from
// the file. A text or empty file answers false with 400.
func (FileSystem) IsBinary(path string) (bool, *wrapper) {
	v, err := sysx.IsBinary(path)
	if err != nil {
		return v, fsFail("IsBinary", err)
	}
	return fsCheck("IsBinary", path, v, os.Stat, fs.ErrInvalid)
}

// FileSize returns the size in bytes, following symbolic links. It returns 0
// on failure.
func (FileSystem) FileSize(path string) (int64, *wrapper) {
	v, err := sysx.FileSize(path)
	return v, fsAck("FileSize", err)
}

// FileMode returns only the permission bits, following symbolic links. It
// returns 0 on failure.
func (FileSystem) FileMode(path string) (os.FileMode, *wrapper) {
	v, err := sysx.FileMode(path)
	return v, fsAck("FileMode", err)
}

// FileModTime returns the modification time, following symbolic links. It
// returns the zero time on failure.
func (FileSystem) FileModTime(path string) (time.Time, *wrapper) {
	v, err := sysx.FileModTime(path)
	return v, fsAck("FileModTime", err)
}

// FileMD5 returns the MD5 of the file as lowercase hex, streaming it. MD5 is
// not collision resistant; use [FileSystem.FileSHA256] against tampering.
func (FileSystem) FileMD5(path string) (string, *wrapper) {
	v, err := sysx.FileMD5(path)
	return v, fsAck("FileMD5", err)
}

// FileSHA256 returns the SHA-256 of the file as lowercase hex, streaming it.
func (FileSystem) FileSHA256(path string) (string, *wrapper) {
	v, err := sysx.FileSHA256(path)
	return v, fsAck("FileSHA256", err)
}

// ReadBytes returns the whole file. It loads the file into memory; for large
// files use [FileSystem.OpenFile].
func (FileSystem) ReadBytes(path string) ([]byte, *wrapper) {
	v, err := sysx.ReadBytes(path)
	return v, fsAck("ReadBytes", err)
}

// ReadString returns the whole file as a string. It loads the file into
// memory; for large files use [FileSystem.OpenFile].
func (FileSystem) ReadString(path string) (string, *wrapper) {
	v, err := sysx.ReadString(path)
	return v, fsAck("ReadString", err)
}

// ReadLines returns all lines without their line endings. It loads the file
// into memory; for large files use [FileSystem.StreamLines]. A line longer
// than bufio.MaxScanTokenSize (64 KiB) fails with bufio.ErrTooLong; the
// lines read before the failure are returned.
func (FileSystem) ReadLines(path string) ([]string, *wrapper) {
	v, err := sysx.ReadLines(path)
	return v, fsAck("ReadLines", err)
}

// Head returns the first n lines, or all of them if the file has fewer. A
// negative n counts as 0. A line longer than bufio.MaxScanTokenSize (64 KiB)
// fails with bufio.ErrTooLong.
func (FileSystem) Head(path string, n int) ([]string, *wrapper) {
	v, err := sysx.Head(path, n)
	return v, fsAck("Head", err)
}

// Tail returns the last n lines, or all of them if the file has fewer. It
// reads backwards from the end and holds what it reads in memory, so a large
// n can load the whole file. If n is 0 or less it returns no lines without
// opening path, so a missing file is not reported.
func (FileSystem) Tail(path string, n int) ([]string, *wrapper) {
	v, err := sysx.Tail(path, n)
	return v, fsAck("Tail", err)
}

// CountLines counts newline characters, streaming the file, so a last line
// without a newline is not counted. On a read failure it returns the count
// so far.
func (FileSystem) CountLines(path string) (int, *wrapper) {
	v, err := sysx.CountLines(path)
	return v, fsAck("CountLines", err)
}

// StreamLines calls handler for each line, holding one line in memory.
// handler must not be nil. An error from handler stops the scan and is
// classified like any other. A line longer than bufio.MaxScanTokenSize (64
// KiB) fails with bufio.ErrTooLong.
func (FileSystem) StreamLines(path string, handler func(string) error) (bool, *wrapper) {
	return fsAckb("StreamLines", sysx.StreamLines(path, handler))
}

// WriteBytes creates or REPLACES the file with data. A new file gets mode
// 0644 and an existing one keeps its mode. Parent directories are not
// created. It is not atomic; see [FileSystem.AtomicWriteBytes].
func (FileSystem) WriteBytes(path string, data []byte) (bool, *wrapper) {
	return fsAckb("WriteBytes", sysx.WriteBytes(path, data))
}

// WriteBytesWithLocked is [FileSystem.WriteBytes] serialized per path within
// the process. It excludes only other users of the same lock, which are this
// method and [FileSystem.AtomicOpenFile], not other writers or processes.
func (FileSystem) WriteBytesWithLocked(path string, data []byte) (bool, *wrapper) {
	return fsAckb("WriteBytesWithLocked", sysx.WriteBytesWithLocked(path, data))
}

// WriteString is [FileSystem.WriteBytes] for a string.
func (FileSystem) WriteString(path, content string) (bool, *wrapper) {
	return fsAckb("WriteString", sysx.WriteString(path, content))
}

// WriteLines creates or REPLACES the file with each element followed by a
// newline. A new file gets mode 0666 before the umask. It is not atomic.
func (FileSystem) WriteLines(path string, lines []string) (bool, *wrapper) {
	return fsAckb("WriteLines", sysx.WriteLines(path, lines))
}

// AtomicWriteBytes REPLACES the file through a synced temporary file in the
// same directory and a rename. An existing file keeps its permission bits; a
// new one gets exactly 0644, whatever the umask. Missing parent directories
// are created. A symbolic link at path is replaced, not written through.
func (FileSystem) AtomicWriteBytes(path string, data []byte) (bool, *wrapper) {
	return fsAckb("AtomicWriteBytes", sysx.AtomicWriteBytes(path, data))
}

// AppendBytes appends data, creating the file with mode 0644 if needed.
// Parent directories are not created.
func (FileSystem) AppendBytes(path string, data []byte) (bool, *wrapper) {
	return fsAckb("AppendBytes", sysx.AppendBytes(path, data))
}

// AppendString is [FileSystem.AppendBytes] for a string.
func (FileSystem) AppendString(path, content string) (bool, *wrapper) {
	return fsAckb("AppendString", sysx.AppendString(path, content))
}

// AppendOrWriteBytes appends data, preceded by sep if the file is not empty.
// It creates the file and its parent directories if needed. Calls for the
// same path, including [FileSystem.AppendOrCopyFrom], are serialized within
// the process.
func (FileSystem) AppendOrWriteBytes(path string, data, sep []byte) (bool, *wrapper) {
	return fsAckb("AppendOrWriteBytes", sysx.AppendOrWriteBytes(path, data, sep))
}

// AppendOrCopyFrom is the streaming form of [FileSystem.AppendOrWriteBytes].
// src must not be nil. If src fails part way, the separator and the bytes
// already copied remain in the file.
func (FileSystem) AppendOrCopyFrom(path string, src io.Reader, sep []byte) (bool, *wrapper) {
	return fsAckb("AppendOrCopyFrom", sysx.AppendOrCopyFrom(path, src, sep))
}

// NewSafeFileWriter returns a writer for path without touching the file
// system, so the response is always successful. Write with
// [FileSystem.SafeWriterWriteBytes] and related methods.
func (FileSystem) NewSafeFileWriter(path string) (*SafeFileWriter, *wrapper) {
	return sysx.NewSafeFileWriter(path), fsOK()
}

// SafeWriterWriteBytes appends data to the writer's file, creating it if
// needed. A nil w fails with [ErrNilResource].
func (FileSystem) SafeWriterWriteBytes(w *SafeFileWriter, data []byte) (bool, *wrapper) {
	if w == nil {
		return fsAckb("SafeWriterWriteBytes", ErrNilResource)
	}
	return fsAckb("SafeWriterWriteBytes", w.WriteBytes(data))
}

// SafeWriterWriteString is [FileSystem.SafeWriterWriteBytes] for a string.
func (FileSystem) SafeWriterWriteString(w *SafeFileWriter, s string) (bool, *wrapper) {
	if w == nil {
		return fsAckb("SafeWriterWriteString", ErrNilResource)
	}
	return fsAckb("SafeWriterWriteString", w.WriteString(s))
}

// SafeWriterOverwrite atomically REPLACES the writer's file with data, as
// [FileSystem.AtomicWriteBytes] does; a mode set with WithPerm is applied. A
// nil w fails with [ErrNilResource].
func (FileSystem) SafeWriterOverwrite(w *SafeFileWriter, data []byte) (bool, *wrapper) {
	if w == nil {
		return fsAckb("SafeWriterOverwrite", ErrNilResource)
	}
	return fsAckb("SafeWriterOverwrite", w.Overwrite(data))
}

// OpenFile opens the file as os.OpenFile does, using perm only if it creates
// the file. On success the caller must close it; on failure the file is nil.
func (FileSystem) OpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper) {
	v, err := sysx.OpenFile(path, flags, perm)
	return v, fsAck("OpenFile", err)
}

// AtomicOpenFile opens the file and locks it: exclusively if flags allow
// writing, otherwise shared. The lock is released on Close. It is advisory
// on Unix and enforced by Windows. A truncating flag takes effect only after
// the lock is held.
//
// The call blocks until the lock is free, and meanwhile other AtomicOpenFile
// and [FileSystem.WriteBytesWithLocked] calls for the same path wait too. Do
// not call it again for a file you hold open with a write lock, or it
// deadlocks. On success the caller must close the file.
func (FileSystem) AtomicOpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper) {
	v, err := sysx.AtomicOpenFile(path, flags, perm)
	return v, fsAck("AtomicOpenFile", err)
}

// CopyFile streams src into dst, REPLACING the content of dst. A new dst
// gets the permission bits of src and an existing one keeps its own. Parent
// directories are not created. Copying a directory, or a file onto itself,
// fails with 400. A failed copy can leave dst partly written.
func (FileSystem) CopyFile(src, dst string) (bool, *wrapper) {
	return fsAckb("CopyFile", sysx.CopyFile(src, dst))
}

// CopyDir copies the directory tree at src to dst, REPLACING files that
// exist. It is not atomic: a failure leaves a partial copy. It fails with
// 400 if src is not a directory, dst is inside src, or a symbolic link
// points outside src. It does not write through a link already in dst.
func (FileSystem) CopyDir(src, dst string) (bool, *wrapper) {
	return fsAckb("CopyDir", sysx.CopyDir(src, dst))
}

// Move renames src to dst, REPLACING a destination file. A non-empty
// destination directory is not merged. Across devices it copies and then
// deletes, which is not atomic and can leave both.
func (FileSystem) Move(src, dst string) (bool, *wrapper) {
	return fsAckb("Move", sysx.Move(src, dst))
}

// Touch creates an empty file, with mode 0666 before the umask, or sets the
// access and modification times of an existing path to now.
func (FileSystem) Touch(path string) (bool, *wrapper) {
	return fsAckb("Touch", sysx.Touch(path))
}

// TruncateFile resizes the file, DISCARDING data beyond size or extending it
// with zeros. A missing file fails with 404 and a negative size with 400.
func (FileSystem) TruncateFile(path string, size int64) (bool, *wrapper) {
	return fsAckb("TruncateFile", sysx.TruncateFile(path, size))
}

// RemoveFileIfExist DELETES the file or empty directory at path. A missing
// path is a success; a non-empty directory fails with 409.
func (FileSystem) RemoveFileIfExist(path string) (bool, *wrapper) {
	return fsAckb("RemoveFileIfExist", sysx.RemoveFileIfExist(path))
}

// CreateDir creates path and its missing parents with mode 0755. An existing
// directory is a success.
func (FileSystem) CreateDir(path string) (bool, *wrapper) {
	return fsAckb("CreateDir", sysx.CreateDir(path))
}

// CreateDirs creates each path and its missing parents with perm, skipping
// empty paths. It stops at the first failure and keeps what it already
// created.
func (FileSystem) CreateDirs(perm fs.FileMode, paths ...string) (bool, *wrapper) {
	return fsAckb("CreateDirs", sysx.CreateDirs(perm, paths...))
}

// CreateSubDirs creates each subdirectory of parent with perm, skipping
// empty names. An empty parent fails with 400. It stops at the first failure
// and keeps what it already created. Names are not confined to parent.
func (FileSystem) CreateSubDirs(perm fs.FileMode, parent string, subdirs ...string) (bool, *wrapper) {
	err := sysx.CreateSubDirs(perm, parent, subdirs...)
	if err != nil && strutil.IsEmpty(parent) {
		err = fmt.Errorf("%w: %w", fs.ErrInvalid, err)
	}
	return fsAckb("CreateSubDirs", err)
}

// RemoveDir RECURSIVELY DELETES path and everything in it, whether it is a
// directory or a file. A missing path is a success.
func (FileSystem) RemoveDir(path string) (bool, *wrapper) {
	return fsAckb("RemoveDir", sysx.RemoveDir(path))
}

// RemoveDirIfExist RECURSIVELY DELETES the directory at path, if there is
// one. A missing path or a file is left alone and is a success. For a
// symbolic link to a directory, only the link is removed; so is a dangling
// link.
func (FileSystem) RemoveDirIfExist(path string) (bool, *wrapper) {
	return fsAckb("RemoveDirIfExist", sysx.RemoveDirIfExist(path))
}

// ClearDir RECURSIVELY DELETES the contents of the directory, keeping the
// directory itself. It stops at the first failure.
func (FileSystem) ClearDir(path string) (bool, *wrapper) {
	return fsAckb("ClearDir", sysx.ClearDir(path))
}

// ListDir returns the names of all entries, sorted.
func (FileSystem) ListDir(path string) ([]string, *wrapper) {
	v, err := sysx.ListDir(path)
	return v, fsAck("ListDir", err)
}

// ListDirFiles returns the sorted names of the regular files. Symbolic links
// are left out.
func (FileSystem) ListDirFiles(path string) ([]string, *wrapper) {
	v, err := sysx.ListDirFiles(path)
	return v, fsAck("ListDirFiles", err)
}

// ListDirDirs returns the sorted names of the subdirectories. Symbolic links
// are left out.
func (FileSystem) ListDirDirs(path string) ([]string, *wrapper) {
	v, err := sysx.ListDirDirs(path)
	return v, fsAck("ListDirDirs", err)
}

// WalkDir walks the tree at root and calls fn for each entry, as sysx.WalkDir
// does: fs.SkipDir and fs.SkipAll work, and symbolic links are not followed. A
// root that is not a directory fails with 400 and a missing one, if fn returns
// the error it is given, with 404. Any other error returned by fn is
// classified like a file system error. fn must not be nil.
func (FileSystem) WalkDir(root string, fn fs.WalkDirFunc) (bool, *wrapper) {
	return fsAckb("WalkDir", sysx.WalkDir(root, fn))
}

// Glob returns the paths that match pattern, as filepath.Glob does. No match is
// an empty slice with a successful response; a malformed pattern fails with
// 400. Errors reading directories are ignored.
func (FileSystem) Glob(pattern string) ([]string, *wrapper) {
	v, err := sysx.Glob(pattern)
	return v, fsAck("Glob", err)
}

// FindFiles returns the sorted paths of the regular files below root whose base
// name matches the wildcard pattern ("*" and "?"). Symbolic links are neither
// returned nor followed. An empty root or pattern, or a root that is not a
// directory, fails with 400 and a missing root with 404. The first error stops
// the search, and the matches found so far are returned.
func (FileSystem) FindFiles(root, pattern string) ([]string, *wrapper) {
	v, err := sysx.FindFiles(root, pattern)
	return v, fsAck("FindFiles", err)
}

// IsDirEmpty reports whether the directory has no entries. A directory with
// entries answers false with 409, a file with 400.
func (FileSystem) IsDirEmpty(path string) (bool, *wrapper) {
	v, err := sysx.IsDirEmpty(path)
	if err != nil {
		return v, fsFail("IsDirEmpty", err)
	}
	return fsCheck("IsDirEmpty", path, v, os.Stat, syscall.ENOTEMPTY)
}

// IsSafeDirEmpty behaves like [FileSystem.IsDirEmpty].
func (FileSystem) IsSafeDirEmpty(path string) (bool, *wrapper) {
	// sysx.IsSafeDirEmpty is IsDirEmpty without the error, which is needed here.
	v, err := sysx.IsDirEmpty(path)
	if err != nil {
		return false, fsFail("IsSafeDirEmpty", err)
	}
	return fsCheck("IsSafeDirEmpty", path, v, os.Stat, syscall.ENOTEMPTY)
}

// BaseName returns the last element of path, as filepath.Base does; "." if
// path is empty.
func (FileSystem) BaseName(path string) (string, *wrapper) {
	return sysx.BaseName(path), fsOK()
}

// DirName returns all but the last element, as filepath.Dir does; "." if
// path is empty.
func (FileSystem) DirName(path string) (string, *wrapper) {
	return sysx.DirName(path), fsOK()
}

// Ext returns the extension of path with its dot, and fails with 400 if
// there is none.
func (FileSystem) Ext(path string) (string, *wrapper) {
	return fsValue("Ext", sysx.Ext(path))
}

// Extname returns the extension of path without its dot, and fails with 400
// if there is none.
func (FileSystem) Extname(path string) (string, *wrapper) {
	return fsValue("Extname", sysx.Extname(path))
}

// JoinPath joins and cleans the elements. It fails with 400 if there is
// nothing to join.
func (FileSystem) JoinPath(elem ...string) (string, *wrapper) {
	return fsValue("JoinPath", sysx.JoinPath(elem...))
}

// CleanPath cleans path lexically, as filepath.Clean does. It does not
// confine it.
func (FileSystem) CleanPath(path string) (string, *wrapper) {
	return sysx.CleanPath(path), fsOK()
}

// IsAbsPath reports whether path is absolute. A relative path answers false
// with 400. The file system is not consulted.
func (FileSystem) IsAbsPath(path string) (bool, *wrapper) {
	if !sysx.IsAbsPath(path) {
		return false, fsFail("IsAbsPath", fs.ErrInvalid)
	}
	return true, fsOK()
}

// PathNoExt returns path without its extension. It fails with 400 if nothing
// is left, as for "" or ".bashrc".
func (FileSystem) PathNoExt(path string) (string, *wrapper) {
	return fsValue("PathNoExt", sysx.PathNoExt(path))
}

// NameNoExt returns the last element of path without its extension; a
// leading dot does not start an extension. It fails with 400 if path is
// empty.
func (FileSystem) NameNoExt(path string) (string, *wrapper) {
	return fsValue("NameNoExt", sysx.NameNoExt(path))
}

// TempDir returns the system directory for temporary files, as os.TempDir
// does. It does not check that it exists.
func (FileSystem) TempDir() (string, *wrapper) {
	return sysx.TempDir(), fsOK()
}

// HumanizeBytes formats a byte count in binary units, for example "1.5 KiB".
// A negative size returns "0 B" and fails with 400.
func (FileSystem) HumanizeBytes(size int64) (string, *wrapper) {
	v := sysx.HumanizeBytes(size)
	if size < 0 {
		return v, fsFail("HumanizeBytes", fs.ErrInvalid)
	}
	return v, fsOK()
}

// MimeFromContent returns the media type detected from the first 512 bytes
// of the file, as sysx.MimeFromContent does. It returns "" on failure.
func (FileSystem) MimeFromContent(path string) (string, *wrapper) {
	v, err := sysx.MimeFromContent(path)
	return v, fsAck("MimeFromContent", err)
}

// MimeFromName returns the media type for the extension of name, or
// [MimeOctetStream] if it is unknown or missing.
func (FileSystem) MimeFromName(name string) (string, *wrapper) {
	return sysx.MimeFromName(name), fsOK()
}

// SplitPath splits path after its final separator, as filepath.Split does.
// It fails with 400 if path is empty.
func (FileSystem) SplitPath(path string) (PathSplit, *wrapper) {
	dir, file := sysx.SplitPath(path)
	split := PathSplit{Dir: dir, File: file}
	if split == (PathSplit{}) {
		return split, fsFail("SplitPath", fs.ErrInvalid)
	}
	return split, fsOK()
}

// AbsPath returns the absolute, cleaned form of path without resolving
// symbolic links.
func (FileSystem) AbsPath(path string) (string, *wrapper) {
	v, err := sysx.AbsPath(path)
	return v, fsAck("AbsPath", err)
}

// HomeDir returns the home directory of the current user.
func (FileSystem) HomeDir() (string, *wrapper) {
	v, err := sysx.HomeDir()
	return v, fsAck("HomeDir", err)
}

// WorkingDir returns the working directory of the process.
func (FileSystem) WorkingDir() (string, *wrapper) {
	v, err := sysx.WorkingDir()
	return v, fsAck("WorkingDir", err)
}

// NewTempFile creates a file with mode 0600 in the system temporary
// directory. On success the caller must Close it, which also removes it.
func (FileSystem) NewTempFile() (*TempFile, *wrapper) {
	v, err := sysx.NewTempFile()
	return v, fsAck("NewTempFile", err)
}

// NewTempFileAt is [FileSystem.NewTempFile] in dir, named after pattern as
// os.CreateTemp does. An empty dir or pattern selects the default.
func (FileSystem) NewTempFileAt(dir, pattern string) (*TempFile, *wrapper) {
	v, err := sysx.NewTempFileAt(dir, pattern)
	return v, fsAck("NewTempFileAt", err)
}

// NewTempFilename is [FileSystem.NewTempFile] named after pattern.
func (FileSystem) NewTempFilename(pattern string) (*TempFile, *wrapper) {
	v, err := sysx.NewTempFilename(pattern)
	return v, fsAck("NewTempFilename", err)
}

// TempFileStat returns the FileInfo of the temporary file. A nil t fails
// with [ErrNilResource].
func (FileSystem) TempFileStat(t *TempFile) (os.FileInfo, *wrapper) {
	v, err := t.Stat()
	return v, fsAck("TempFileStat", err)
}

// NewMemBlob wraps data without copying it, so the caller must not modify
// data while the blob is in use.
func (FileSystem) NewMemBlob(data []byte) (*MemBlob, *wrapper) {
	return sysx.NewMemBlob(data), fsOK()
}

// NewResource returns an empty resource. Load it with FromBytes, FromString
// or one of the ResourceFrom methods of [FileSystem], and Close it. Loading
// again replaces the content without closing the previous one.
func (FileSystem) NewResource() (*Resource, *wrapper) {
	return sysx.NewResource(), fsOK()
}

// ResourceFromFile adopts the open file f into r and rewinds it. Close
// closes f and keeps it on disk unless WithRemoveOnClose(true) was called. A
// nil r or f fails with [ErrNilResource]; the result is nil only when r is.
func (FileSystem) ResourceFromFile(r *Resource, f *os.File) (*Resource, *wrapper) {
	if r == nil {
		return nil, fsFail("ResourceFromFile", ErrNilResource)
	}
	v, err := r.FromFile(f)
	return v, fsAck("ResourceFromFile", err)
}

// ResourceFromPath opens the file at path and adopts it into r, as
// [FileSystem.ResourceFromFile] does. If autoClose is true the file is
// closed before the method returns, so the content cannot be read
// afterwards; pass false to read it. A nil r or an empty path fails with
// [ErrNilResource].
func (FileSystem) ResourceFromPath(r *Resource, path string, autoClose bool) (*Resource, *wrapper) {
	if r == nil {
		return nil, fsFail("ResourceFromPath", ErrNilResource)
	}
	v, err := r.FromPath(path, autoClose)
	return v, fsAck("ResourceFromPath", err)
}

// ResourceFromReader reads all of src into r, keeping it in memory up to the
// spill threshold of r and in a temporary file beyond that. A nil r or src
// fails with [ErrNilResource].
func (FileSystem) ResourceFromReader(r *Resource, src io.Reader) (*Resource, *wrapper) {
	if r == nil {
		return nil, fsFail("ResourceFromReader", ErrNilResource)
	}
	v, err := r.FromReader(src)
	return v, fsAck("ResourceFromReader", err)
}

// ResourceFromTempFile creates a temporary file, fills it using write and
// makes it the content of r. A nil r or write fails with [ErrNilResource].
// If write fails, the file is closed and its error is classified like any
// other.
func (FileSystem) ResourceFromTempFile(r *Resource, write func(io.Writer) error) (*Resource, *wrapper) {
	if r == nil {
		return nil, fsFail("ResourceFromTempFile", ErrNilResource)
	}
	v, err := r.FromTempFile(write)
	return v, fsAck("ResourceFromTempFile", err)
}

// ResourceRewind seeks the content back to its start. A nil r, or one
// without content, fails with [ErrNilResource].
func (FileSystem) ResourceRewind(r *Resource) (bool, *wrapper) {
	return fsAckb("ResourceRewind", r.Rewind())
}

// ResourceCopyTo streams the content from its current position into dst and
// returns the bytes written; rewind first to copy it all again. The resource
// stays open. A nil r, or one without content, fails with [ErrNilResource].
func (FileSystem) ResourceCopyTo(r *Resource, dst io.Writer) (int64, *wrapper) {
	n, err := r.CopyTo(dst)
	return n, fsAck("ResourceCopyTo", err)
}

// ResourceDrain is [FileSystem.ResourceCopyTo] discarding the content.
func (FileSystem) ResourceDrain(r *Resource) (int64, *wrapper) {
	n, err := r.Drain()
	return n, fsAck("ResourceDrain", err)
}

// ResourceReadAll rewinds and returns the whole content. It loads it into
// memory; use [FileSystem.ResourceCopyTo] for large resources. A nil r, or
// one without content, fails with [ErrNilResource].
func (FileSystem) ResourceReadAll(r *Resource) (string, *wrapper) {
	v, err := r.ReadAll()
	return v, fsAck("ResourceReadAll", err)
}

// ResourceReadAllBytes is [FileSystem.ResourceReadAll] returning bytes.
func (FileSystem) ResourceReadAllBytes(r *Resource) ([]byte, *wrapper) {
	v, err := r.ReadAllBytes()
	return v, fsAck("ResourceReadAllBytes", err)
}
