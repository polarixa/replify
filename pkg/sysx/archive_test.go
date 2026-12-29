package sysx_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// tree returns the files and directories below root, with file contents.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			out = append(out, filepath.ToSlash(rel)+"/")
			return nil
		}
		data, err := os.ReadFile(path)
		out = append(out, filepath.ToSlash(rel)+"="+string(data))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type zipEntry struct{ name, data string }

func makeZip(t *testing.T, entries ...zipEntry) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "a.zip")
	seed(t, path, buf.String(), 0o600)
	return path
}

func TestZipRoundTrip(t *testing.T) {
	src := t.TempDir()
	for _, dir := range []string{"sub/deep", "void"} {
		if err := os.MkdirAll(filepath.Join(src, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	seed(t, filepath.Join(src, "a.txt"), "alpha", 0o600)
	seed(t, filepath.Join(src, "empty"), "", 0o644)
	seed(t, filepath.Join(src, "sub/deep/b.bin"), strings.Repeat("\x00b", 40_000), 0o644)
	want := tree(t, src)
	if runtime.GOOS != "windows" {
		if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
			t.Fatal(err)
		}
	}

	// The archive is inside the source and is written twice.
	archive := filepath.Join(src, "out.zip")
	for range 2 {
		if err := sysx.ZipDir(src, archive); err != nil {
			t.Fatal(err)
		}
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	zr.Close()
	wantNames := []string{"a.txt", "empty", "sub/", "sub/deep/", "sub/deep/b.bin", "void/"}
	if !slices.Equal(names, wantNames) {
		t.Errorf("entries = %v", names)
	}

	dst := filepath.Join(t.TempDir(), "out")
	for range 2 { // Extracting again replaces the files.
		if err := sysx.Unzip(archive, dst, 1<<20); err != nil {
			t.Fatal(err)
		}
	}
	if got := tree(t, dst); !slices.Equal(got, want) {
		t.Errorf("tree = %.200q", got)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(dst, "a.txt")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, %v", info.Mode(), err)
		}
	}
	if err := sysx.ZipDir(filepath.Join(src, "a.txt"), archive); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ZipDir(file) = %v", err)
	}
}

func TestUnzip_ZipSlip(t *testing.T) {
	for _, name := range []string{"../evil", "a/../../evil", "/evil", "..", "."} {
		parent := t.TempDir()
		dst := filepath.Join(parent, "dst")
		// A good entry first: nothing at all may be extracted.
		err := sysx.Unzip(makeZip(t, zipEntry{"good", "g"}, zipEntry{name, "pwned"}), dst, 0)
		if !errors.Is(err, sysx.ErrUnsafePath) {
			t.Errorf("%q: %v", name, err)
		}
		if got := tree(t, parent); len(got) != 0 {
			t.Errorf("%q: wrote %v", name, got)
		}
	}
}

func TestUnzip_ExistingSymlink(t *testing.T) {
	skipWithoutSymlinks(t)
	outside, dst := t.TempDir(), t.TempDir()
	seed(t, filepath.Join(outside, "f"), "keep", 0o600)
	for link, target := range map[string]string{"dir": outside, "file": filepath.Join(outside, "f")} {
		if err := os.Symlink(target, filepath.Join(dst, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"dir/f", "dir/new", "dir/sub/new", "file"} {
		err := sysx.Unzip(makeZip(t, zipEntry{name, "pwned"}), dst, 0)
		if !errors.Is(err, sysx.ErrPathEscape) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if got := tree(t, outside); !slices.Equal(got, []string{"f=keep"}) {
		t.Errorf("outside = %v", got)
	}
}

func TestUnzip_Cap(t *testing.T) {
	bomb := makeZip(t, zipEntry{"a", strings.Repeat("\x00", 600)}, zipEntry{"b", strings.Repeat("\x00", 600)})
	dst := filepath.Join(t.TempDir(), "dst")
	for _, max := range []int64{1, 600, 1199} {
		if err := sysx.Unzip(bomb, dst, max); !errors.Is(err, sysx.ErrFileTooLarge) {
			t.Errorf("cap %d: %v", max, err)
		}
		if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("cap %d: something was written", max)
		}
	}
	for _, max := range []int64{0, 1200} {
		if err := sysx.Unzip(bomb, dst, max); err != nil {
			t.Errorf("cap %d: %v", max, err)
		}
	}
	if err := sysx.Unzip(bomb, dst, -1); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("negative cap: %v", err)
	}
}

func TestGzip(t *testing.T) {
	d := t.TempDir()
	src, gz, out := filepath.Join(d, "f"), filepath.Join(d, "f.gz"), filepath.Join(d, "out")
	data := strings.Repeat("payload ", 20_000)
	seed(t, src, data, 0o600)
	if err := sysx.GzipFile(src, gz); err != nil {
		t.Fatal(err)
	}
	if err := sysx.GunzipFile(gz, out); err != nil {
		t.Fatal(err)
	}
	if got := contentOf(t, out); got != data {
		t.Errorf("round trip: %d bytes", len(got))
	}
	if size, _ := sysx.FileSize(gz); size >= int64(len(data)) {
		t.Errorf("not compressed: %d", size)
	}

	// A failure leaves the destination alone and no temporary file behind.
	compressed := contentOf(t, gz)
	for name, bad := range map[string]string{
		"empty": "", "text": "not gzip at all", "cut": compressed[:len(compressed)/2],
		"crc": compressed[:len(compressed)-8] + "\x00\x00\x00\x00\x00\x00\x00\x00",
	} {
		path := filepath.Join(d, name)
		seed(t, path, bad, 0o600)
		if err := sysx.GunzipFile(path, out); !errors.Is(err, sysx.ErrCorruptArchive) {
			t.Errorf("%s: %v", name, err)
		}
		if contentOf(t, out) != data {
			t.Errorf("%s: destination changed", name)
		}
	}
	if err := sysx.Unzip(filepath.Join(d, "text"), d, 0); !errors.Is(err, sysx.ErrCorruptArchive) {
		t.Errorf("Unzip(text) = %v", err)
	}
	if err := sysx.GzipFile(src, src); !errors.Is(err, fs.ErrInvalid) || contentOf(t, src) != data {
		t.Errorf("same file: %v", err)
	}
	if matches, _ := filepath.Glob(filepath.Join(d, ".tmp_*")); len(matches) != 0 {
		t.Errorf("left %v", matches)
	}
}

func TestCleanupOldFiles(t *testing.T) {
	d := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	if err := os.MkdirAll(filepath.Join(d, "sub.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old.log", "new.log", "old.txt", "sub.log/deep.log"} {
		seed(t, filepath.Join(d, name), "x", 0o600)
		if name != "new.log" {
			if err := os.Chtimes(filepath.Join(d, name), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Chtimes(filepath.Join(d, "sub.log"), old, old); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("old.txt", filepath.Join(d, "link.log")); err != nil {
			t.Fatal(err)
		}
	}

	n, err := sysx.CleanupOldFiles(d, "*.log", 24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("removed %d, %v", n, err)
	}
	for name, kept := range map[string]bool{"old.log": false, "sub.log/deep.log": false, "new.log": true, "old.txt": true, "sub.log": true} {
		if _, err := os.Lstat(filepath.Join(d, name)); (err == nil) != kept {
			t.Errorf("%s: kept = %v", name, err == nil)
		}
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Lstat(filepath.Join(d, "link.log")); err != nil {
			t.Errorf("link removed: %v", err)
		}
	}
	if _, err := sysx.CleanupOldFiles(d, "*", -time.Second); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("negative age: %v", err)
	}
	if _, err := sysx.CleanupOldFiles(filepath.Join(d, "missing"), "*", 0); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing dir: %v", err)
	}
}
