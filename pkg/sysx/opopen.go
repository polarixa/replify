package sysx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// OpenFile opens the named file with the specified flags (e.g. CWA, RO, RW)
// and permission bits (e.g. 0644).
//
// By using the FileOpenFlags type, this function provides IDE auto-completion
// and type safety, guiding developers to use the predefined convenience constants.
//
// Parameters:
//   - `path`:  the file system path to open.
//   - `flags`: the type-safe FileOpenFlags combination.
//   - `perm`:  the os.FileMode to apply if the file is created.
//
// Returns:
//
//	(*os.File, error): a handle to the open file and nil on success, or
//	nil and a non-nil error if the file cannot be opened.
//
// Example:
//
//	// IDEs will suggest CWA, CWT, RO, etc. when typing the second argument.
//	f, err := sysx.OpenFile("app.log", sysx.CWA, 0644)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer f.Close()
func OpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(path, int(flags), perm)
}

// AtomicOpenFile opens a file with strong consistency and isolation guarantees.
// It uses a combination of in-process mutexes (via getFileMutex) and
// cross-process advisory locking (flock/LockFileEx) to ensure that the file
// handle is protected from concurrent access.
//
// The lock is automatically released when the returned f.Close() is called.
//
// Parameters:
//   - `path`:  the file system path to open.
//   - `flags`: the type-safe FileOpenFlags combination.
//   - `perm`:  the os.FileMode to apply if the file is created.
//
// Returns:
//
//	(*os.File, error): a handle to the isolated file and nil on success.
//
// Example:
//
//	f, err := sysx.AtomicOpenFile("config.json", sysx.RW, 0644)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer f.Close() // releases the lock
func AtomicOpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, error) {
	// 1. In-process synchronisation
	mu := getFileMutex(path)
	mu.Lock()
	defer mu.Unlock()

	// 2. Open the file and 3. take the advisory lock
	return openLocked(path, flags, perm, lockFile)
}

// TryAtomicOpenFile is [AtomicOpenFile] without waiting. If the file is
// locked, or another call in this process is opening or writing it through the
// per-path lock, it fails at once with an error matching [ErrLocked].
//
// Parameters:
//   - `path`:  the file system path to open.
//   - `flags`: the type-safe FileOpenFlags combination.
//   - `perm`:  the os.FileMode to apply if the file is created.
//
// Returns:
//
// The locked file, which the caller must close to release the lock, or an
// error. A missing file may be created even if the lock is then refused.
func TryAtomicOpenFile(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, error) {
	mu := getFileMutex(path)
	if !mu.TryLock() {
		return nil, &fs.PathError{Op: "lock", Path: path, Err: ErrLocked}
	}
	defer mu.Unlock()

	return openLocked(path, flags, perm, tryLockFile)
}

// AtomicOpenFileContext is [AtomicOpenFile] with a bounded wait: it retries
// [TryAtomicOpenFile], pausing 10ms and then twice as long each time up to
// 100ms, until it gets the lock or ctx is done.
//
// Waiting callers are not served in order, and one can starve while callers of
// AtomicOpenFile keep the file busy.
//
// Parameters:
//   - `ctx`:   bounds the wait; it must not be nil.
//   - `path`:  the file system path to open.
//   - `flags`: the type-safe FileOpenFlags combination.
//   - `perm`:  the os.FileMode to apply if the file is created.
//
// Returns:
//
// The locked file, which the caller must close. When ctx is done, also before
// the first attempt, the error is ctx.Err().
//
// Example:
//
//	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
//	defer cancel()
//	f, err := sysx.AtomicOpenFileContext(ctx, "state.json", sysx.CRW, 0o600)
func AtomicOpenFileContext(ctx context.Context, path string, flags FileOpenFlags, perm os.FileMode) (*os.File, error) {
	if ctx == nil {
		return nil, fmt.Errorf("sysx: AtomicOpenFileContext: nil context: %w", fs.ErrInvalid)
	}
	delay := 10 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		f, err := TryAtomicOpenFile(path, flags, perm)
		if !errors.Is(err, ErrLocked) {
			return f, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
		delay = min(2*delay, 100*time.Millisecond)
	}
}

// WithFileLock opens path for reading and writing, creating it with perm if
// needed, takes an exclusive lock, waiting for it, and calls fn with the file.
// The file is unlocked and closed when fn returns or panics.
//
// The file is not truncated and its offset is 0. fn must not close it or keep
// it.
//
// The lock is not reentrant: inside fn, calling WithFileLock, AtomicOpenFile,
// AtomicOpenFileContext or WriteBytesWithLocked for the same path can deadlock.
//
// Parameters:
//   - `path`: the file to lock.
//   - `perm`: the os.FileMode to apply if the file is created.
//   - `fn`:   the work to do while the lock is held; it must not be nil.
//
// Returns:
//
// The error of fn, otherwise the error of locking, unlocking or closing.
//
// Example:
//
//	err := sysx.WithFileLock("counter", 0o600, func(f *os.File) error {
//	    _, err := f.WriteString("1")
//	    return err
//	})
func WithFileLock(path string, perm os.FileMode, fn func(*os.File) error) (err error) {
	if fn == nil {
		return fmt.Errorf("sysx: WithFileLock: nil function: %w", fs.ErrInvalid)
	}
	f, err := AtomicOpenFile(path, CRW, perm)
	if err != nil {
		return err
	}
	// Deferred so that a panic in fn still releases the lock.
	defer func() {
		releaseErr := errors.Join(unlockFile(f), f.Close())
		if err == nil {
			err = releaseErr
		}
	}()
	return fn(f)
}

// openLocked opens path and locks it with lock: exclusively if flags allow
// writing, otherwise shared. The caller holds the mutex of path.
func openLocked(path string, flags FileOpenFlags, perm os.FileMode, lock func(*os.File, bool) error) (*os.File, error) {
	// Determine mode: RO uses shared, anything else uses exclusive
	isWrite := (int(flags) & (os.O_WRONLY | os.O_RDWR)) != 0
	truncate := isWrite && int(flags)&os.O_TRUNC != 0
	openFlags := int(flags)
	if truncate {
		// Truncating while opening would destroy data another holder of the
		// lock is using, so it is done after the lock is taken.
		openFlags = lockedOpenFlags(openFlags)
	}

	f, err := os.OpenFile(path, openFlags, perm)
	if err != nil {
		return nil, err
	}

	if err := lock(f, isWrite); err != nil {
		f.Close()
		return nil, fmt.Errorf("sysx: failed to acquire advisory lock on %s: %w", path, err)
	}

	if truncate {
		info, err := f.Stat()
		if err == nil && info.Mode().IsRegular() {
			err = f.Truncate(0)
		}
		if err != nil {
			f.Close()
			return nil, err
		}
	}

	return f, nil
}

// String returns a human-readable label for the flag combination.
//
// Parameters:
//   - `f`: the FileOpenFlags combination.
//
// Returns:
//
//	A string containing the label.
//
// Example:
//
//	fmt.Println(sysx.CWA.String()) // "CWA (CREATE|WRONLY|APPEND)"
func (f FileOpenFlags) String() string {
	switch f {
	case CWA:
		return "CWA (CREATE|WRONLY|APPEND)"
	case CWT:
		return "CWT (CREATE|WRONLY|TRUNC)"
	case CW:
		return "CW (CREATE|WRONLY)"
	case AW:
		return "AW (APPEND|WRONLY)"
	case TW:
		return "TW (TRUNC|WRONLY)"
	case RO:
		return "RO (RDONLY)"
	case RW:
		return "RW (RDWR)"
	case CRW:
		return "CRW (RDWR|CREATE)"
	case CRWT:
		return "CRWT (RDWR|CREATE|TRUNC)"
	case ARW:
		return "ARW (RDWR|APPEND)"
	case CRWA:
		return "CRWA (RDWR|CREATE|APPEND)"
	case TARW:
		return "TARW (RDWR|APPEND|TRUNC)"
	case TRW:
		return "TRW (RDWR|TRUNC)"
	default:
		return "Unknown (Custom Flags)"
	}
}

// IsValid reports whether the flag combination is one of the predefined constants.
//
// Parameters:
//   - `f`: the FileOpenFlags combination.
//
// Returns:
//
//	bool: true if the flag combination is valid, false otherwise.
//
// Example:
//
//	fmt.Println(sysx.CWA.IsValid()) // true
//	fmt.Println(sysx.FileOpenFlags(999).IsValid()) // false
func (f FileOpenFlags) IsValid() bool {
	switch f {
	case CWA, CWT, CW, AW, TW, RO, RW, CRW, CRWT, ARW, CRWA, TARW, TRW:
		return true
	default:
		return false
	}
}
