package replify

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// newTestRoot returns a RootFS over <dir>/base, next to <dir>/secret.
func newTestRoot(t *testing.T) (r *RootFS, dir string) {
	t.Helper()
	dir = t.TempDir()
	for path, data := range map[string]string{"secret": "secret", "base/a.txt": "alpha", "base/sub/b.txt": "beta"} {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, w := FS.OpenRoot(filepath.Join(dir, "base"))
	wantFSOK(t, w)
	t.Cleanup(func() { r.Close() })
	return r, dir
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks are not available")
		}
		t.Fatal(err)
	}
}

// wantDenied checks that every operation on name fails with status, without
// leaking a path or the content of the file outside the root.
func wantDenied(t *testing.T, r *RootFS, dir, name string, status int) {
	t.Helper()
	data, read := r.ReadFile(name)
	_, write := r.WriteFile(name, []byte("pwned"), 0o644)
	names, list := r.ListDir(name)
	if data != nil || names != nil {
		t.Errorf("%q: returned data %q, names %v", name, data, names)
	}
	for _, w := range []*wrapper{read, write, list} {
		if w.StatusCode() != status {
			t.Errorf("%q: status = %d, want %d (%v)", name, w.StatusCode(), status, w.Cause())
		}
		if strings.Contains(w.JSON(), filepath.Base(filepath.Dir(dir))) {
			t.Errorf("%q: serialized response exposes a path: %s", name, w.JSON())
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "secret")); err != nil || string(got) != "secret" {
		t.Fatalf("%q: outside file is %q, %v", name, got, err)
	}
}

func TestRootFS_LexicalEscapes(t *testing.T) {
	r, dir := newTestRoot(t)
	for _, name := range []string{"", "..", "../", "../secret", "sub/..", "sub/../../secret", filepath.Join(dir, "secret"), "a\x00"} {
		wantDenied(t, r, dir, name, 400)
		if ok, w := r.Remove(name); ok || w.StatusCode() != 400 {
			t.Errorf("Remove(%q) = %v, %d", name, ok, w.StatusCode())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "secret")); err != nil {
		t.Fatal(err)
	}
	if ok, w := r.Remove("."); ok || w.StatusCode() != 400 {
		t.Errorf("root removed: %d", w.StatusCode())
	}
}

func TestRootFS_SymlinkEscapes(t *testing.T) {
	r, dir := newTestRoot(t)
	base := filepath.Join(dir, "base")
	for link, target := range map[string]string{
		"up": "..", "upslash": "../", "file": "../secret", "abs": filepath.Join(dir, "secret"),
		"chain": "up/", "deep": "sub/../..", "dangling": "../created", "sub/up2": "../..",
	} {
		symlink(t, filepath.FromSlash(target), filepath.Join(base, link))
	}
	for _, name := range []string{
		"up", "upslash", "upslash/secret", "up/secret", "file", "abs", "chain", "chain/secret",
		"deep", "dangling", "sub/up2", "sub/up2/secret",
	} {
		wantDenied(t, r, dir, name, 403)
		if _, err := fs.ReadFile(r.FS(), name); err == nil {
			t.Errorf("FS read %q succeeded", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "created")); !os.IsNotExist(err) {
		t.Errorf("a file was created outside the root: %v", err)
	}
	// Removing a link removes the link only.
	ok, w := r.Remove("file")
	wantFSOK(t, w)
	if _, err := os.Stat(filepath.Join(dir, "secret")); !ok || err != nil {
		t.Errorf("Remove(link) = %v, %v", ok, err)
	}
	if _, w := r.Remove("up/secret"); w.StatusCode() != 403 {
		t.Errorf("Remove through a link: %d", w.StatusCode())
	}
}

func TestRootFS_Operations(t *testing.T) {
	r, dir := newTestRoot(t)
	_, w := r.WriteFile("sub/new", []byte("n"), 0o600)
	wantFSOK(t, w)

	// Links that stay inside the root are followed.
	symlink(t, "sub", filepath.Join(dir, "base", "in"))
	symlink(t, filepath.FromSlash("sub/.."), filepath.Join(dir, "base", "self"))
	symlink(t, "loop", filepath.Join(dir, "base", "loop"))
	for name, want := range map[string]string{"a.txt": "alpha", "in/b.txt": "beta", "self/a.txt": "alpha"} {
		data, w := r.ReadFile(name)
		wantFSOK(t, w)
		if string(data) != want {
			t.Errorf("ReadFile(%q) = %q", name, data)
		}
	}
	names, w := r.ListDir("in")
	wantFSOK(t, w)
	if !slices.Equal(names, []string{"b.txt", "new"}) {
		t.Errorf("ListDir = %v", names)
	}
	for name, status := range map[string]int{"missing": 404, "a.txt/x": 400, "sub": 400, "loop": 500} {
		_, w := r.ReadFile(name)
		if name == "loop" {
			if !w.IsError() {
				t.Error("link loop succeeded")
			}
		} else if w.StatusCode() != status {
			t.Errorf("ReadFile(%q) status = %d, want %d", name, w.StatusCode(), status)
		}
	}
	_, w = r.Remove("sub/new")
	wantFSOK(t, w)

	var nilRoot *RootFS
	if _, w := nilRoot.ReadFile("a"); w.StatusCode() != 400 {
		t.Errorf("nil ReadFile: %d", w.StatusCode())
	}
	if _, err := nilRoot.FS().Open("."); err == nil {
		t.Error("nil FS opened")
	}
	if _, w := nilRoot.Close(); !w.IsError() {
		t.Error("nil Close succeeded")
	}
	if _, w := FS.OpenRoot(""); w.StatusCode() != 400 {
		t.Errorf("OpenRoot(empty): %d", w.StatusCode())
	}
	if root, w := FS.OpenRoot(filepath.Join(dir, "missing")); root != nil || w.StatusCode() != 404 {
		t.Errorf("OpenRoot(missing): %d", w.StatusCode())
	}
}

func TestRootFS_FileServer(t *testing.T) {
	r, dir := newTestRoot(t)
	symlink(t, filepath.FromSlash("../secret"), filepath.Join(dir, "base", "leak"))
	symlink(t, "..", filepath.Join(dir, "base", "up"))
	srv := httptest.NewServer(http.FileServer(http.FS(r.FS())))
	defer srv.Close()

	for _, tt := range []struct {
		path   string
		status int
		body   string
	}{
		{"/a.txt", 200, "alpha"},
		{"/sub/b.txt", 200, "beta"},
		{"/", 200, "a.txt"},
		{"/sub/", 200, "b.txt"},
		{"/missing", 404, ""},
		{"/leak", 403, ""},
		{"/up/secret", 403, ""},
		{"/up/", 403, ""},
		{"/..%2fsecret", 0, ""},
	} {
		resp, err := http.Get(srv.URL + tt.path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if tt.status != 0 && resp.StatusCode != tt.status || tt.status == 0 && resp.StatusCode < 400 {
			t.Errorf("GET %s: status %d, want %d", tt.path, resp.StatusCode, tt.status)
		}
		if !strings.Contains(string(body), tt.body) || string(body) == "secret" {
			t.Errorf("GET %s: body %q", tt.path, body)
		}
	}
}

func TestFS_SafeJoinAndMimeFromContent(t *testing.T) {
	d := t.TempDir()
	if _, w := FS.SafeJoin(d, "../x"); w.StatusCode() != 400 {
		t.Errorf("SafeJoin: %d", w.StatusCode())
	}
	got, w := FS.SafeJoin(d, "x")
	wantFSOK(t, w)
	_, ww := FS.WriteString(got, "plain")
	wantFSOK(t, ww)
	ct, w := FS.MimeFromContent(got)
	wantFSOK(t, w)
	if ct != "text/plain; charset=utf-8" {
		t.Errorf("MimeFromContent = %q", ct)
	}
	ct, w = FS.MimeFromContent(filepath.Join(d, "missing"))
	if ct != "" || w.StatusCode() != 404 || strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
		t.Errorf("MimeFromContent(missing) = %q, %s", ct, w.JSON())
	}
}
