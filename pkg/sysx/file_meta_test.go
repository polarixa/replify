package sysx_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

func skipWithoutSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra rights on Windows")
	}
}

func TestChmodChtimes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	seed(t, path, "x", 0o600)
	for _, mode := range []os.FileMode{0o400, 0o600} {
		if err := sysx.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != mode {
			t.Errorf("mode = %v, want %v", info.Mode().Perm(), mode)
		}
	}

	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := sysx.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
	if got, err := sysx.FileModTime(path); err != nil || !got.Equal(when) {
		t.Errorf("mtime = %v, %v", got, err)
	}
	if err := sysx.Chtimes(path, time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := sysx.FileModTime(path); !got.Equal(when) {
		t.Errorf("zero time changed mtime to %v", got)
	}

	missing := filepath.Join(t.TempDir(), "missing")
	for _, err := range []error{sysx.Chmod(missing, 0o600), sysx.Chtimes(missing, when, when)} {
		var pathErr *fs.PathError
		if !errors.Is(err, fs.ErrNotExist) || !errors.As(err, &pathErr) {
			t.Errorf("error not preserved: %v", err)
		}
	}
}

func TestChown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	seed(t, path, "x", 0o600)
	err := sysx.Chown(path, -1, -1)
	if runtime.GOOS == "windows" {
		if !errors.Is(err, sysx.ErrChownUnsupported) || !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("err = %v", err)
		}
		return
	}
	if err != nil {
		t.Errorf("Chown(-1, -1) = %v", err)
	}
	if err := sysx.Chown(filepath.Join(t.TempDir(), "missing"), -1, -1); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}

func TestSymlinks(t *testing.T) {
	skipWithoutSymlinks(t)
	d := t.TempDir()
	target, link := filepath.Join(d, "target"), filepath.Join(d, "link")
	seed(t, target, "x", 0o600)

	if err := sysx.CreateSymlink("target", link); err != nil {
		t.Fatal(err)
	}
	if got, err := sysx.ReadLink(link); err != nil || got != "target" {
		t.Errorf("ReadLink = %q, %v", got, err)
	}
	want, err := filepath.EvalSymlinks(target) // The temp dir can itself be a link.
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sysx.EvalSymlinks(link); err != nil || got != want {
		t.Errorf("EvalSymlinks = %q, %v; want %q", got, err, want)
	}
	if err := sysx.CreateSymlink("target", link); !errors.Is(err, fs.ErrExist) {
		t.Errorf("existing link: %v", err)
	}
	if _, err := sysx.ReadLink(target); err == nil {
		t.Error("ReadLink of a regular file succeeded")
	}

	dangling := filepath.Join(d, "dangling")
	if err := sysx.CreateSymlink("nowhere", dangling); err != nil {
		t.Fatal(err)
	}
	if got, err := sysx.ReadLink(dangling); err != nil || got != "nowhere" {
		t.Errorf("ReadLink(dangling) = %q, %v", got, err)
	}
	if _, err := sysx.EvalSymlinks(dangling); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("EvalSymlinks(dangling) = %v", err)
	}
	if got, err := sysx.UniqueName(dangling); err != nil || got != dangling+" (1)" {
		t.Errorf("UniqueName(dangling) = %q, %v", got, err)
	}
}

func TestFilesEqual(t *testing.T) {
	d := t.TempDir()
	big := bytes.Repeat([]byte("ab"), 50_000) // Several chunks.
	changed := bytes.Clone(big)
	changed[len(changed)-1] = 'x'
	files := map[string][]byte{"a": big, "same": big, "changed": changed, "short": big[1:], "empty": nil, "empty2": nil}
	for name, data := range files {
		seed(t, filepath.Join(d, name), string(data), 0o600)
	}
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"a", "a", true}, {"a", "same", true}, {"empty", "empty2", true},
		{"a", "changed", false}, {"a", "short", false}, {"a", "empty", false},
	} {
		got, err := sysx.FilesEqual(filepath.Join(d, tt.a), filepath.Join(d, tt.b))
		if err != nil || got != tt.want {
			t.Errorf("FilesEqual(%s, %s) = %v, %v", tt.a, tt.b, got, err)
		}
	}
	a, missing := filepath.Join(d, "a"), filepath.Join(d, "missing")
	for _, tt := range []struct {
		a, b string
		want error
	}{
		{a, missing, fs.ErrNotExist}, {missing, a, fs.ErrNotExist}, {missing, missing, fs.ErrNotExist},
		{a, d, fs.ErrInvalid}, {d, d, fs.ErrInvalid},
	} {
		if got, err := sysx.FilesEqual(tt.a, tt.b); got || !errors.Is(err, tt.want) {
			t.Errorf("FilesEqual(%s, %s) = %v, %v", tt.a, tt.b, got, err)
		}
	}
}

func TestUniqueName(t *testing.T) {
	d := t.TempDir()
	// Each name is created after it is returned, to take it.
	for _, chain := range [][]string{
		{"f.txt", "f (1).txt", "f (2).txt"},
		{"noext", "noext (1)"},
		{".env", ".env (1)"},
		{"a.tar.gz", "a.tar (1).gz"},
	} {
		for _, want := range chain {
			got, err := sysx.UniqueName(filepath.Join(d, chain[0]))
			if err != nil || got != filepath.Join(d, want) {
				t.Fatalf("UniqueName(%s) = %q, %v; want %s", chain[0], got, err, want)
			}
			seed(t, got, "", 0o600)
		}
	}
	if _, err := sysx.UniqueName(""); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty: %v", err)
	}
}

func TestUniqueName_Exhausted(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "f")
	seed(t, path, "", 0o600)
	for range 1000 {
		next, err := sysx.UniqueName(path)
		if err != nil {
			t.Fatal(err)
		}
		seed(t, next, "", 0o600)
	}
	got, err := sysx.UniqueName(path)
	if got != "" || !errors.Is(err, sysx.ErrNoUniqueName) || !errors.Is(err, fs.ErrExist) {
		t.Errorf("got %q, %v", got, err)
	}
}
