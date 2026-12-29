package replify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFS_Locking(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "f")

	held, w := FS.TryAtomicOpenFile(path, CRW, 0o600)
	wantFSOK(t, w)

	f, w := FS.TryAtomicOpenFile(path, RW, 0)
	if f != nil {
		t.Fatal("got a file while locked")
	}
	wantFSFailure(t, w, 423, ReasonCodeResourceLocked, CategoryConcurrencyIdempotency)
	if strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
		t.Errorf("serialized response exposes a path: %s", w.JSON())
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)
	_, w = FS.AtomicOpenFileContext(ctx, path, RW, 0)
	wantFSFailure(t, w, 499, ReasonCodeJobCancelled, CategorySystem)
	if !errors.Is(w, context.Canceled) {
		t.Errorf("errors.Is(context.Canceled) = false: %v", w.Cause())
	}

	deadline, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	_, w = FS.AtomicOpenFileContext(deadline, path, RW, 0)
	wantFSFailure(t, w, 408, ReasonCodeRequestTimeout, CategorySystem)

	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	f, w = FS.AtomicOpenFileContext(context.Background(), path, RW, 0)
	wantFSOK(t, w)
	f.Close()

	ok, w := FS.WithFileLock(path, 0o600, func(f *os.File) error {
		_, err := f.WriteString("x")
		return err
	})
	if !ok {
		t.Fatal(w.Cause())
	}
	ok, w = FS.WithFileLock(path, 0o600, nil)
	if ok || w.StatusCode() != 400 {
		t.Errorf("nil fn: %v, %d", ok, w.StatusCode())
	}
}
