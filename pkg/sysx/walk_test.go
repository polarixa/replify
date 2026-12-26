package sysx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"

	"github.com/polarixa/replify/pkg/sysx"
)

// walkTree creates a nested tree and returns its root.
func walkTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"a.txt", "a/b.txt", "a/b/c.txt", "a/b/d.log", "e.txt/inner.log"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// rel turns paths into sorted-as-returned slash paths relative to root.
func rel(t *testing.T, root string, paths []string) []string {
	t.Helper()
	out := make([]string, len(paths))
	for i, path := range paths {
		r, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = filepath.ToSlash(r)
	}
	return out
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
}

func TestFindFiles(t *testing.T) {
	t.Parallel()
	root := walkTree(t)
	file := filepath.Join(root, "a.txt")

	tests := []struct {
		name, root, pattern string
		want                []string
		wantErr             error
	}{
		{name: "nested, sorted by path, directories excluded", root: root, pattern: "*.txt", want: []string{"a.txt", "a/b.txt", "a/b/c.txt"}},
		{name: "single character", root: root, pattern: "?.log", want: []string{"a/b/d.log"}},
		{name: "base name only", root: root, pattern: "a/b.txt", want: []string{}},
		{name: "case sensitive", root: root, pattern: "*.TXT", want: []string{}},
		{name: "no matches", root: root, pattern: "*.zip", want: []string{}},
		{name: "empty root", root: "", pattern: "*", want: []string{}, wantErr: fs.ErrInvalid},
		{name: "empty pattern", root: root, pattern: "", want: []string{}, wantErr: fs.ErrInvalid},
		{name: "missing root", root: filepath.Join(root, "missing"), pattern: "*", want: []string{}, wantErr: fs.ErrNotExist},
		{name: "file as root", root: file, pattern: "*", want: []string{}, wantErr: syscall.ENOTDIR},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sysx.FindFiles(tt.root, tt.pattern)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if got == nil {
				t.Fatal("result is nil")
			}
			if g := rel(t, root, got); !slices.Equal(g, tt.want) {
				t.Errorf("got %v, want %v", g, tt.want)
			}
		})
	}
}

func TestWalk_DoesNotFollowSymlinks(t *testing.T) {
	t.Parallel()
	root, outside := walkTree(t), walkTree(t)
	symlink(t, outside, filepath.Join(root, "dirlink"))
	symlink(t, filepath.Join(outside, "a.txt"), filepath.Join(root, "filelink.txt"))

	found, err := sysx.FindFiles(root, "*.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := rel(t, root, found), []string{"a.txt", "a/b.txt", "a/b/c.txt"}; !slices.Equal(got, want) {
		t.Errorf("FindFiles = %v, want %v", got, want)
	}

	// A link as the root is not followed either.
	called := false
	err = sysx.WalkDir(filepath.Join(root, "dirlink"), func(string, fs.DirEntry, error) error {
		called = true
		return nil
	})
	if !errors.Is(err, syscall.ENOTDIR) || called {
		t.Errorf("WalkDir(link) error = %v, called = %v", err, called)
	}
}

func TestWalkDir(t *testing.T) {
	t.Parallel()
	root := walkTree(t)
	stop := errors.New("stop")

	tests := []struct {
		name    string
		root    string
		visit   func(rel string) error
		want    []string
		wantErr error
	}{
		{name: "nested", root: root, want: []string{".", "a", "a/b", "a/b/c.txt", "a/b/d.log", "a/b.txt", "a.txt", "e.txt", "e.txt/inner.log"}},
		{name: "skip directory", root: root, visit: func(r string) error {
			if r == "a" {
				return fs.SkipDir
			}
			return nil
		}, want: []string{".", "a", "a.txt", "e.txt", "e.txt/inner.log"}},
		{name: "skip all", root: root, visit: func(string) error { return fs.SkipAll }, want: []string{"."}},
		{name: "callback error", root: root, visit: func(string) error { return stop }, want: []string{"."}, wantErr: stop},
		{name: "missing root", root: filepath.Join(root, "missing"), want: []string{"missing"}, wantErr: fs.ErrNotExist},
		{name: "file as root", root: filepath.Join(root, "a.txt"), wantErr: syscall.ENOTDIR},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen []string
			err := sysx.WalkDir(tt.root, func(path string, _ fs.DirEntry, err error) error {
				r := rel(t, root, []string{path})[0]
				seen = append(seen, r)
				if err != nil || tt.visit == nil {
					return err
				}
				return tt.visit(r)
			})
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if !slices.Equal(seen, tt.want) {
				t.Errorf("visited %v, want %v", seen, tt.want)
			}
		})
	}
}

func TestGlob(t *testing.T) {
	t.Parallel()
	root := walkTree(t)

	tests := []struct {
		name, pattern string
		want          []string
		wantErr       error
	}{
		{name: "one level", pattern: "*.txt", want: []string{"a.txt", "e.txt"}},
		{name: "nested", pattern: "a/*/*.log", want: []string{"a/b/d.log"}},
		{name: "no matches", pattern: "*.zip", want: []string{}},
		{name: "missing directory", pattern: "missing/*", want: []string{}},
		{name: "invalid pattern", pattern: "[", wantErr: filepath.ErrBadPattern},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := sysx.Glob(filepath.Join(root, filepath.FromSlash(tt.pattern)))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				return
			}
			if got == nil || !slices.Equal(rel(t, root, got), tt.want) {
				t.Errorf("got %#v, want %v", got, tt.want)
			}
		})
	}
}

func TestFindFiles_UnreadableDirectory(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions are not enforced")
	}
	root := walkTree(t)
	locked := filepath.Join(root, "a", "b")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	got, err := sysx.FindFiles(root, "*.txt")
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("error = %v, want permission denied", err)
	}
	// The walk stops at a/b; only what was visited before it is returned.
	if g := rel(t, root, got); len(g) != 0 {
		t.Errorf("got %v, want none found before the unreadable directory", g)
	}
}
