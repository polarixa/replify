// Package main limits the size of an upload directory with WriteWithQuota. The
// quota is checked before writing, so concurrent writers can exceed it: here a
// mutex serializes them. A mutex covers one process only.
//
// The size of a file being replaced still counts against the quota.
//
// Expected: 2 of 10 writers succeed and 8 get 507, the directory holds 80
// bytes, a replacement that would fit is still refused, and "../x" is 400.
//
// Run: go run -race ./examples/103_fs_quota
package main

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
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

const quota = 100

func run(dir string) error {
	fsys := replify.FS
	data := []byte(strings.Repeat("x", 40))

	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		statuses = make(map[int]int)
	)
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			_, w := fsys.WriteWithQuota(dir, "upload-"+strconv.Itoa(i), data, quota)
			statuses[w.StatusCode()]++
		}()
	}
	wg.Wait()
	size, err := exutil.Value(fsys.DirSize(dir))
	if err != nil {
		return err
	}
	slogger.Info("writers", slogger.Int("stored", statuses[200]), slogger.Int("refused", statuses[507]),
		slogger.Int64("bytes", size))

	stored, err := exutil.Value(fsys.ListDirFiles(dir))
	if err != nil {
		return err
	}
	ok, w := fsys.WriteWithQuota(dir, filepath.Base(stored[0]), data, quota)
	exutil.Show("WriteWithQuota(replace)", ok, w)
	slogger.Info("cause", slogger.Bool("ErrQuotaExceeded", errors.Is(w, replify.ErrQuotaExceeded)))

	ok, w = fsys.WriteWithQuota(dir, "../x", data, quota)
	exutil.Show("WriteWithQuota(../x)", ok, w)
	return nil
}
