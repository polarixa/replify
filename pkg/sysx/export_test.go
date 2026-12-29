package sysx

import (
	"context"
	"io"
	"sync"
)

// FileMutexForTest exposes the per-path lock so tests can check how paths are keyed.
func FileMutexForTest(path string) *sync.Mutex {
	return getFileMutex(path)
}

// MoveAcrossDevicesForTest exposes the cross-device path of Move, which a test
// cannot reach with a single temporary directory.
func MoveAcrossDevicesForTest(src, dst string) error {
	return moveAcrossDevices(src, dst)
}

// ContextCopyForTest exposes the copy loop of the context functions, so that a
// test can cancel it while a slow reader is being read.
func ContextCopyForTest(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	return contextCopy(ctx)(dst, src)
}
