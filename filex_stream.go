package replify

import (
	"context"

	"github.com/polarixa/replify/pkg/sysx"
)

// CopyFileContext is [FileSystem.CopyFile] that stops when ctx is done: a
// cancelled context fails with 499 and an expired deadline with 408, and
// errors.Is matches ctx.Err(). dst can then be left partly written.
func (FileSystem) CopyFileContext(ctx context.Context, src, dst string) (bool, *wrapper) {
	return fsAckb("CopyFileContext", sysx.CopyFileContext(ctx, src, dst))
}

// CopyDirContext is [FileSystem.CopyDir] that stops when ctx is done, with the
// statuses of [FileSystem.CopyFileContext]. A partial tree can remain.
func (FileSystem) CopyDirContext(ctx context.Context, src, dst string) (bool, *wrapper) {
	return fsAckb("CopyDirContext", sysx.CopyDirContext(ctx, src, dst))
}

// StreamLinesContext is [FileSystem.StreamLines] that stops when ctx is done,
// with the statuses of [FileSystem.CopyFileContext]. Lines already passed to
// handler have been processed.
func (FileSystem) StreamLinesContext(ctx context.Context, path string, handler func(string) error) (bool, *wrapper) {
	return fsAckb("StreamLinesContext", sysx.StreamLinesContext(ctx, path, handler))
}

// CopyFileProgress is [FileSystem.CopyFile] that calls fn with the progress,
// as sysx.CopyFileProgress does: fn runs on the goroutine of the caller and
// must be fast. With a non-nil fn, src must be a regular file.
func (FileSystem) CopyFileProgress(src, dst string, fn func(done, total int64)) (bool, *wrapper) {
	return fsAckb("CopyFileProgress", sysx.CopyFileProgress(src, dst, fn))
}
