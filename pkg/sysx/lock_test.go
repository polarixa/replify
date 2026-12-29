package sysx_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// mustTryLock fails the test unless the lock on path is free.
func mustTryLock(t *testing.T, path string) {
	t.Helper()
	f, err := sysx.TryAtomicOpenFile(path, sysx.CRW, 0o600)
	if err != nil {
		t.Fatalf("lock is not free: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTryAtomicOpenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	held, err := sysx.AtomicOpenFile(path, sysx.CRW, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := held.WriteString("data"); err != nil {
		t.Fatal(err)
	}
	for _, flags := range []sysx.FileOpenFlags{sysx.RO, sysx.RW, sysx.CRWT} {
		f, err := sysx.TryAtomicOpenFile(path, flags, 0o600)
		if f != nil || !errors.Is(err, sysx.ErrLocked) {
			t.Errorf("%v: got %v, %v; want ErrLocked", flags, f, err)
		}
	}
	// A refused truncating open leaves the content alone.
	buf := make([]byte, 4)
	if _, err := held.ReadAt(buf, 0); err != nil || string(buf) != "data" {
		t.Errorf("content = %q, %v", buf, err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	mustTryLock(t, path)

	// Readers share the lock and exclude a writer.
	first, err := sysx.TryAtomicOpenFile(path, sysx.RO, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := sysx.TryAtomicOpenFile(path, sysx.RO, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if _, err := sysx.TryAtomicOpenFile(path, sysx.RW, 0); !errors.Is(err, sysx.ErrLocked) {
		t.Errorf("writer beside readers: %v", err)
	}
}

func TestTryAtomicOpenFile_WhileBlockingCallerWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	held, err := sysx.AtomicOpenFile(path, sysx.CRW, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := sysx.AtomicOpenFile(path, sysx.CRW, 0o600)
		if err == nil {
			err = f.Close()
		}
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)

	// The waiter holds the in-process mutex, and these must not block on it.
	if _, err := sysx.TryAtomicOpenFile(path, sysx.RW, 0); !errors.Is(err, sysx.ErrLocked) {
		t.Errorf("got %v, want ErrLocked", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := sysx.AtomicOpenFileContext(ctx, path, sysx.RW, 0); err != context.DeadlineExceeded {
		t.Errorf("got %v, want deadline", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAtomicOpenFileContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	held, err := sysx.AtomicOpenFile(path, sysx.CRW, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	f, err := sysx.AtomicOpenFileContext(ctx, path, sysx.RW, 0)
	if f != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, %v; want context.Canceled", f, err)
	}

	// The lock is acquired once it is released.
	time.AfterFunc(50*time.Millisecond, func() { held.Close() })
	wait, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	f, err = sysx.AtomicOpenFileContext(wait, path, sysx.RW, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	// A done context does not acquire even a free lock.
	if f, err := sysx.AtomicOpenFileContext(ctx, path, sysx.RW, 0); f != nil || err != context.Canceled {
		t.Errorf("got %v, %v", f, err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := sysx.AtomicOpenFileContext(wait, missing, sysx.RO, 0); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("open error: %v", err)
	}
}

func TestWithFileLock_Releases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	boom := errors.New("boom")

	var used *os.File
	err := sysx.WithFileLock(path, 0o600, func(f *os.File) error {
		used = f
		if _, err := sysx.TryAtomicOpenFile(path, sysx.RW, 0); !errors.Is(err, sysx.ErrLocked) {
			t.Errorf("not locked inside fn: %v", err)
		}
		return boom
	})
	if err != boom {
		t.Errorf("err = %v", err)
	}
	if err := used.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("file was left open: %v", err)
	}
	mustTryLock(t, path)

	func() {
		defer func() {
			if p := recover(); p != "fn panics" {
				t.Errorf("recover = %v", p)
			}
		}()
		_ = sysx.WithFileLock(path, 0o600, func(f *os.File) error {
			used = f
			panic("fn panics")
		})
	}()
	if err := used.Close(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("file was left open after a panic: %v", err)
	}
	mustTryLock(t, path)

	if err := sysx.WithFileLock(path, 0o600, nil); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("nil fn: %v", err)
	}
}

func TestWithFileLock_Serializes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "counter")
	const workers = 20
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// An unlocked read, pause and write would lose updates.
			err := sysx.WithFileLock(path, 0o600, func(f *os.File) error {
				data, err := io.ReadAll(f)
				if err != nil {
					return err
				}
				n, _ := strconv.Atoi(string(data))
				time.Sleep(time.Millisecond)
				_, err = f.WriteAt([]byte(strconv.Itoa(n+1)), 0)
				return err
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, err := os.ReadFile(path); err != nil || string(got) != strconv.Itoa(workers) {
		t.Errorf("counter = %q, %v; want %d", got, err, workers)
	}
}
