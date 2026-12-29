package sysx_test

import (
	"bytes"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/polarixa/replify/pkg/sysx"
)

func TestDirSize(t *testing.T) {
	d := t.TempDir()
	var want int64
	for name, size := range map[string]int{"a": 3, "empty": 0, "sub/b": 500, "sub/deep/c": 7} {
		path := filepath.Join(d, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		seed(t, path, string(make([]byte, size)), 0o600)
		want += int64(size)
	}
	sparse := filepath.Join(d, "sparse")
	seed(t, sparse, "", 0o600)
	if err := os.Truncate(sparse, 1<<20); err != nil {
		t.Fatal(err)
	}
	want += 1 << 20

	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "big")
		seed(t, outside, "0123456789", 0o600)
		for link, target := range map[string]string{"file": outside, "dir": filepath.Dir(outside), "gone": "nowhere"} {
			if err := os.Symlink(target, filepath.Join(d, link)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := sysx.DirSize(filepath.Join(d, "dir")); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("link as root: %v", err)
		}
	}

	if got, err := sysx.DirSize(d); err != nil || got != want {
		t.Errorf("DirSize = %d, %v; want %d", got, err, want)
	}
	if got, err := sysx.DirSize(t.TempDir()); err != nil || got != 0 {
		t.Errorf("empty dir = %d, %v", got, err)
	}
	if _, err := sysx.DirSize(sparse); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("file as root: %v", err)
	}
	if _, err := sysx.DirSize(filepath.Join(d, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestDiskUsage(t *testing.T) {
	d := t.TempDir()
	file := filepath.Join(d, "f")
	seed(t, file, "x", 0o600)
	for _, path := range []string{d, file} {
		u, err := sysx.DiskUsage(path)
		if errors.Is(err, errors.ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil || u.Total == 0 || u.Free > u.Total || u.Used > u.Total {
			t.Errorf("DiskUsage = %+v, %v", u, err)
		}
	}
	if _, err := sysx.DiskUsage(filepath.Join(d, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestPartialReads(t *testing.T) {
	d := t.TempDir()
	path, empty, sparse := filepath.Join(d, "f"), filepath.Join(d, "empty"), filepath.Join(d, "sparse")
	seed(t, path, "0123456789", 0o600)
	seed(t, empty, "", 0o600)
	seed(t, sparse, "", 0o600)
	if err := os.Truncate(sparse, 1<<16); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		path      string
		offset, n int64
		want      string
	}{
		{path, 0, 4, "0123"}, {path, 8, 100, "89"}, {path, 10, 1, ""}, {path, 99, 1, ""},
		{path, math.MaxInt64, math.MaxInt64, ""}, {path, 1, math.MaxInt64, "123456789"},
		{path, 3, 0, ""}, {empty, 0, 5, ""}, {sparse, 100, 3, "\x00\x00\x00"},
	} {
		got, err := sysx.ReadRange(tt.path, tt.offset, tt.n)
		if err != nil || got == nil || string(got) != tt.want {
			t.Errorf("ReadRange(%d, %d) = %q, %v; want %q", tt.offset, tt.n, got, err, tt.want)
		}
	}
	for _, args := range [][2]int64{{-1, 1}, {0, -1}} {
		if _, err := sysx.ReadRange(path, args[0], args[1]); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ReadRange(%v) = %v", args, err)
		}
	}

	for _, max := range []int64{10, 11, math.MaxInt64} {
		if got, err := sysx.ReadBytesLimited(path, max); err != nil || string(got) != "0123456789" {
			t.Errorf("ReadBytesLimited(%d) = %q, %v", max, got, err)
		}
	}
	for _, max := range []int64{0, 9} {
		if got, err := sysx.ReadBytesLimited(path, max); got != nil || !errors.Is(err, sysx.ErrFileTooLarge) {
			t.Errorf("ReadBytesLimited(%d) = %q, %v", max, got, err)
		}
	}
	if got, err := sysx.ReadBytesLimited(empty, 0); err != nil || len(got) != 0 {
		t.Errorf("empty = %q, %v", got, err)
	}
	if got, err := sysx.ReadBytesLimited(sparse, 1<<16); err != nil || !bytes.Equal(got, make([]byte, 1<<16)) {
		t.Errorf("sparse: %d bytes, %v", len(got), err)
	}
	if _, err := sysx.ReadBytesLimited(path, -1); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("negative max: %v", err)
	}

	for n, want := range map[int64]string{-1: "", 0: "", 3: "789", 10: "0123456789", math.MaxInt64: "0123456789"} {
		if got, err := sysx.TailBytes(path, n); err != nil || string(got) != want {
			t.Errorf("TailBytes(%d) = %q, %v", n, got, err)
		}
	}

	missing := filepath.Join(d, "missing")
	for _, n := range []int64{-1, 0, 5} {
		if _, err := sysx.TailBytes(missing, n); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("TailBytes(missing, %d) = %v", n, err)
		}
	}
	if _, err := sysx.ReadRange(d, 0, 1); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ReadRange(dir) = %v", err)
	}
	if _, err := sysx.FileETag(d); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("FileETag(dir) = %v", err)
	}
}
