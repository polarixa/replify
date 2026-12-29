// Package main updates a counter file from many goroutines with WithFileLock,
// which locks, calls the function and always unlocks, also on a panic. The
// lock is not reentrant: do not lock the same file again inside the function.
//
// Expected: a counter of 50; a second lock attempt inside the function is
// refused with 423; the lock is free again after a panic.
//
// Run: go run -race ./examples/88_fs_with_file_lock
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

const workers = 50

func run(dir string) error {
	path := filepath.Join(dir, "counter")

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- exutil.Done(replify.FS.WithFileLock(path, 0o600, increment))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return err
		}
	}
	count, err := exutil.Value(replify.FS.ReadString(path))
	if err != nil {
		return err
	}
	slogger.Info("counter", slogger.String("value", count))

	err = exutil.Done(replify.FS.WithFileLock(path, 0o600, func(*os.File) error {
		// TryAtomicOpenFile reports the lock instead of deadlocking.
		f, w := replify.FS.TryAtomicOpenFile(path, replify.RW, 0)
		exutil.Show("TryAtomicOpenFile(inside)", f != nil, w)
		return nil
	}))
	if err != nil {
		return err
	}

	if err := recovering(path); err != nil {
		slogger.Info("recovered", slogger.Err(err))
	}
	f, err := exutil.Value(replify.FS.TryAtomicOpenFile(path, replify.RW, 0))
	if err != nil {
		return err
	}
	slogger.Info("lock is free after the panic")
	return f.Close()
}

// increment reads the number in f and writes it back plus one.
func increment(f *os.File) error {
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	n := 0
	if len(data) > 0 {
		if n, err = strconv.Atoi(string(data)); err != nil {
			return err
		}
	}
	_, err = f.WriteAt([]byte(strconv.Itoa(n+1)), 0)
	return err
}

// recovering turns a panic raised under the lock into an error.
func recovering(path string) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = errors.New(fmt.Sprint("panic: ", p))
		}
	}()
	return exutil.Done(replify.FS.WithFileLock(path, 0o600, func(*os.File) error {
		panic("handler failed")
	}))
}
