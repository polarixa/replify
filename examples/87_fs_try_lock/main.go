// Package main takes file locks without waiting forever: TryAtomicOpenFile
// fails at once, and AtomicOpenFileContext waits until a context is done. Use
// them in request handlers, where AtomicOpenFile could block indefinitely.
// The lock is released by closing the file.
//
// Expected: 423 while the lock is held, 408 after the deadline, 499 when
// cancelled, and success once the holder has closed the file.
//
// Run: go run ./examples/87_fs_try_lock
package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
	"github.com/polarixa/replify/pkg/sysx"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) error {
	path := filepath.Join(dir, "state.lock")

	held, err := exutil.Value(replify.FS.TryAtomicOpenFile(path, replify.CRW, 0o600))
	if err != nil {
		return err
	}

	busy, w := replify.FS.TryAtomicOpenFile(path, replify.RW, 0)
	exutil.Show("TryAtomicOpenFile(held)", busy != nil, w)
	slogger.Info("busy", slogger.Bool("ErrLocked", errors.Is(w, sysx.ErrLocked)))

	deadline, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	late, w := replify.FS.AtomicOpenFileContext(deadline, path, replify.RW, 0)
	exutil.Show("AtomicOpenFileContext(deadline)", late != nil, w)

	cancelled, stop := context.WithCancel(context.Background())
	stop()
	gone, w := replify.FS.AtomicOpenFileContext(cancelled, path, replify.RW, 0)
	exutil.Show("AtomicOpenFileContext(cancelled)", gone != nil, w)

	// The holder releases while another caller waits.
	released := make(chan error, 1)
	time.AfterFunc(100*time.Millisecond, func() { released <- held.Close() })

	wait, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	f, err := exutil.Value(replify.FS.AtomicOpenFileContext(wait, path, replify.RW, 0))
	if err != nil {
		return err
	}
	slogger.Info("acquired after the holder closed")
	return errors.Join(<-released, f.Close())
}
