package sysx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/polarixa/replify/pkg/sysx"
)

func linkTarget(t *testing.T, link string) string {
	t.Helper()
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// entries lists the names in dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func TestSwapSymlink(t *testing.T) {
	skipWithoutSymlinks(t)
	dir := t.TempDir()
	for _, release := range []string{"v1", "v2"} {
		seed(t, filepath.Join(dir, release, "name"), release, 0o600)
	}
	link := filepath.Join(dir, "current")

	// Created when missing, then retargeted.
	for _, target := range []string{"v1", "v2", "v2"} {
		if err := sysx.SwapSymlink(link, target); err != nil {
			t.Fatal(err)
		}
		if got := linkTarget(t, link); got != target {
			t.Errorf("target = %q, want %q", got, target)
		}
		if got := contentOf(t, filepath.Join(link, "name")); got != target {
			t.Errorf("content = %q, want %q", got, target)
		}
	}
	// The old release is not touched, and no temporary link stays.
	if got := entries(t, dir); strings.Join(got, ",") != "current,v1,v2" {
		t.Errorf("entries = %v", got)
	}
	if err := sysx.SwapSymlink(link, "missing"); err != nil || linkTarget(t, link) != "missing" {
		t.Errorf("dangling target: %v", err)
	}
}

func TestSwapSymlink_Refuses(t *testing.T) {
	skipWithoutSymlinks(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	seed(t, file, "keep", 0o600)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{file, sub} {
		if err := sysx.SwapSymlink(link, "x"); !errors.Is(err, fs.ErrExist) {
			t.Errorf("%s: %v", link, err)
		}
	}
	if contentOf(t, file) != "keep" {
		t.Error("file changed")
	}
	for _, args := range [][2]string{{"", "x"}, {filepath.Join(dir, "l"), ""}} {
		if err := sysx.SwapSymlink(args[0], args[1]); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("%q: %v", args, err)
		}
	}
	if err := sysx.SwapSymlink(filepath.Join(dir, "no", "link"), "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing directory: %v", err)
	}
	if got := entries(t, dir); strings.Join(got, ",") != "file,sub" {
		t.Errorf("entries = %v", got)
	}
}

func TestSwapSymlink_NeverMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SwapSymlink is not atomic on Windows")
	}
	link := filepath.Join(t.TempDir(), "current")
	if err := sysx.SwapSymlink(link, "v0"); err != nil {
		t.Fatal(err)
	}
	var (
		wg      sync.WaitGroup
		done    = make(chan struct{})
		started sync.WaitGroup
	)
	for range 4 {
		wg.Add(1)
		started.Add(1)
		go func() {
			defer wg.Done()
			for first := true; ; first = false {
				target, err := os.Readlink(link)
				if first {
					started.Done()
				}
				if err != nil || (target != "v0" && target != "v1") {
					t.Errorf("Readlink = %q, %v", target, err)
					return
				}
				select {
				case <-done:
					return
				default:
				}
			}
		}()
	}
	started.Wait()
	for i := range 100 {
		if err := sysx.SwapSymlink(link, []string{"v1", "v0"}[i%2]); err != nil {
			t.Error(err)
			break
		}
	}
	close(done)
	wg.Wait()
}

func TestWithStaging(t *testing.T) {
	parent := t.TempDir()
	boom := errors.New("boom")
	var staging string
	fill := func(dir string) {
		staging = dir
		if filepath.Dir(dir) != parent || !strings.HasPrefix(filepath.Base(dir), ".staging-") {
			t.Errorf("staging = %q", dir)
		}
		seed(t, filepath.Join(dir, "sub", "f"), "x", 0o600)
	}
	removed := func() {
		t.Helper()
		if _, err := os.Lstat(staging); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("staging remains: %v", err)
		}
	}

	if err := sysx.WithStaging(parent, func(dir string) error { fill(dir); return nil }); err != nil {
		t.Fatal(err)
	}
	removed()
	if err := sysx.WithStaging(parent, func(dir string) error { fill(dir); return boom }); err != boom {
		t.Errorf("err = %v", err)
	}
	removed()
	func() {
		defer func() {
			if got := recover(); got != "kaboom" {
				t.Errorf("recovered %v", got)
			}
		}()
		_ = sysx.WithStaging(parent, func(dir string) error { fill(dir); panic("kaboom") })
	}()
	removed()

	// What fn moves out survives.
	release := filepath.Join(parent, "v1")
	if err := sysx.WithStaging(parent, func(dir string) error { fill(dir); return os.Rename(dir, release) }); err != nil {
		t.Fatal(err)
	}
	if contentOf(t, filepath.Join(release, "sub", "f")) != "x" {
		t.Error("release is incomplete")
	}

	called := func(string) error { t.Error("fn called"); return nil }
	if err := sysx.WithStaging("", called); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty parent: %v", err)
	}
	if err := sysx.WithStaging(parent, nil); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("nil fn: %v", err)
	}
	if err := sysx.WithStaging(filepath.Join(parent, "missing"), called); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing parent: %v", err)
	}
}
