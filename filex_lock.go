package replify

import (
	"context"
	"os"

	"github.com/polarixa/replify/pkg/sysx"
)

// TryAtomicOpenFile is [FileSystem.AtomicOpenFile] without waiting. If the
// file is locked, or being opened or written through the per-path lock in this
// process, it fails at once with 423. On success the caller must close the
// file; on failure it is nil.
func (FileSystem) TryAtomicOpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper) {
	v, err := sysx.TryAtomicOpenFile(path, flags, perm)
	return v, fsAck("TryAtomicOpenFile", err)
}

// AtomicOpenFileContext is [FileSystem.AtomicOpenFile] that gives up when ctx
// is done, as sysx.AtomicOpenFileContext does: a cancelled context fails with
// 499 and an expired deadline with 408, and errors.Is matches ctx.Err(). On
// success the caller must close the file; on failure it is nil.
func (FileSystem) AtomicOpenFileContext(ctx context.Context, path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper) {
	v, err := sysx.AtomicOpenFileContext(ctx, path, flags, perm)
	return v, fsAck("AtomicOpenFileContext", err)
}

// WithFileLock opens or creates path, calls fn while holding an exclusive lock
// on it, and always unlocks and closes it, also if fn panics, as
// sysx.WithFileLock does. An error from fn is classified like a file system
// error. A nil fn fails with 400.
//
// The lock is not reentrant: inside fn, locking the same path again can
// deadlock.
func (FileSystem) WithFileLock(path string, perm os.FileMode, fn func(*os.File) error) (bool, *wrapper) {
	return fsAckb("WithFileLock", sysx.WithFileLock(path, perm, fn))
}
