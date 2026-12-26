package sysx

import "sync"

// FileMutexForTest exposes the per-path lock so tests can check how paths are keyed.
func FileMutexForTest(path string) *sync.Mutex {
	return getFileMutex(path)
}

// MoveAcrossDevicesForTest exposes the cross-device path of Move, which a test
// cannot reach with a single temporary directory.
func MoveAcrossDevicesForTest(src, dst string) error {
	return moveAcrossDevices(src, dst)
}
