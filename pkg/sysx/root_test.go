package sysx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/polarixa/replify/pkg/sysx"
)

func TestSafeJoin(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{"", "..", "../x", "a/../b", "a/../../b", "/etc/passwd", base, "a\x00b"} {
		got, err := sysx.SafeJoin(base, name)
		if got != "" || !errors.Is(err, sysx.ErrUnsafePath) || !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("SafeJoin(%q) = %q, %v", name, got, err)
		}
	}
	for name, want := range map[string]string{
		"a": "a", "a/./b": "a/b", "a//b/": "a/b", ".": "", "..a": "..a",
	} {
		got, err := sysx.SafeJoin(base, name)
		if err != nil || got != filepath.Join(base, want) {
			t.Errorf("SafeJoin(%q) = %q, %v", name, got, err)
		}
	}
	if _, err := sysx.SafeJoin("", "a"); err == nil {
		t.Error("empty base accepted")
	}
}

func TestOpenRoot(t *testing.T) {
	root, err := sysx.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := root.Close(); err != nil {
		t.Error(err)
	}
	if _, err := sysx.OpenRoot(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing base: %v", err)
	}
}

func TestMimeFromContent(t *testing.T) {
	d := t.TempDir()
	for name, tt := range map[string]struct {
		data string
		want string
	}{
		"png.txt":   {"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", "image/png"},
		"text.png":  {"hello, world\n", "text/plain; charset=utf-8"},
		"empty":     {"", "text/plain; charset=utf-8"},
		"long.html": {"<html>" + string(make([]byte, 2048)), "text/html; charset=utf-8"},
	} {
		path := filepath.Join(d, name)
		if err := os.WriteFile(path, []byte(tt.data), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := sysx.MimeFromContent(path); err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tt.want)
		}
	}
	for _, path := range []string{d, filepath.Join(d, "missing")} {
		if got, err := sysx.MimeFromContent(path); err == nil || got != "" {
			t.Errorf("MimeFromContent(%q) = %q, %v", path, got, err)
		}
	}
}
