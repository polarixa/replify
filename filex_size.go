package replify

import "github.com/polarixa/replify/pkg/sysx"

// Usage is the space of a file system, returned by [FileSystem.DiskUsage].
type Usage = sysx.Usage

// ErrFileTooLarge reports that a file exceeds the limit given to
// [FileSystem.ReadBytesLimited].
var ErrFileTooLarge = sysx.ErrFileTooLarge

// DirSize returns the sum of the sizes of the regular files below path, as
// sysx.DirSize does. Symbolic links are not followed. A path that is not a
// directory fails with 400. It returns 0 on failure.
func (FileSystem) DirSize(path string) (int64, *wrapper) {
	v, err := sysx.DirSize(path)
	return v, fsAck("DirSize", err)
}

// DiskUsage returns the space of the file system that holds path. It fails
// with 501 on systems other than Linux, macOS and Windows.
func (FileSystem) DiskUsage(path string) (Usage, *wrapper) {
	v, err := sysx.DiskUsage(path)
	return v, fsAck("DiskUsage", err)
}

// ReadRange returns up to n bytes starting at offset; fewer at the end of the
// file is a success. A negative offset or n fails with 400.
func (FileSystem) ReadRange(path string, offset, n int64) ([]byte, *wrapper) {
	v, err := sysx.ReadRange(path, offset, n)
	return v, fsAck("ReadRange", err)
}

// ReadBytesLimited returns the whole file if it has at most max bytes. A
// larger file fails with 413 and matches [ErrFileTooLarge]; a negative max
// fails with 400.
func (FileSystem) ReadBytesLimited(path string, max int64) ([]byte, *wrapper) {
	v, err := sysx.ReadBytesLimited(path, max)
	return v, fsAck("ReadBytesLimited", err)
}

// TailBytes returns the last n bytes, or the whole file if it is shorter. If n
// is 0 or less it returns no bytes, but a missing file still fails with 404.
func (FileSystem) TailBytes(path string, n int64) ([]byte, *wrapper) {
	v, err := sysx.TailBytes(path, n)
	return v, fsAck("TailBytes", err)
}

// FileETag returns the ETag that [wrapper.ServeFile] sends for the file when
// the response is not compressed; with gzip it sends the weak form "W/...".
// It returns "" on failure.
func (FileSystem) FileETag(path string) (string, *wrapper) {
	v, err := sysx.FileETag(path)
	return v, fsAck("FileETag", err)
}
