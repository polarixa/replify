package replify

import (
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestFS_Metadata(t *testing.T) {
	d := t.TempDir()
	p := func(name string) string { return filepath.Join(d, name) }
	for _, name := range []string{"a", "b"} {
		_, w := FS.WriteString(p(name), name)
		wantFSOK(t, w)
	}

	_, w := FS.Chmod(p("a"), 0o600)
	wantFSOK(t, w)
	now := time.Now()
	_, w = FS.Chtimes(p("a"), now, now)
	wantFSOK(t, w)

	// Files that differ are not a failure.
	equal, w := FS.FilesEqual(p("a"), p("b"))
	wantFSOK(t, w)
	if equal {
		t.Error("different files reported equal")
	}
	equal, w = FS.FilesEqual(p("a"), p("a"))
	wantFSOK(t, w)
	if !equal {
		t.Error("a file differs from itself")
	}
	_, w = FS.FilesEqual(p("a"), p("missing"))
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	if strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
		t.Errorf("serialized response exposes a path: %s", w.JSON())
	}

	name, w := FS.UniqueName(p("a"))
	wantFSOK(t, w)
	if name != p("a (1)") {
		t.Errorf("UniqueName = %q", name)
	}

	ok, w := FS.Chown(p("a"), -1, -1)
	if runtime.GOOS == "windows" {
		wantFSFailure(t, w, 501, ReasonCodeNotImplemented, CategorySystem)
		return
	}
	if !ok {
		t.Fatal(w.Cause())
	}

	_, w = FS.CreateSymlink("a", p("link"))
	wantFSOK(t, w)
	target, w := FS.ReadLink(p("link"))
	wantFSOK(t, w)
	resolved, w := FS.EvalSymlinks(p("link"))
	wantFSOK(t, w)
	if target != "a" || filepath.Base(resolved) != "a" {
		t.Errorf("target = %q, resolved = %q", target, resolved)
	}
	_, w = FS.CreateSymlink("a", p("link"))
	wantFSFailure(t, w, 409, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle)
	_, w = FS.ReadLink(p("a"))
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)
	_, w = FS.CreateSymlink("nowhere", p("dangling"))
	wantFSOK(t, w)
	got, w := FS.EvalSymlinks(p("dangling"))
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	if got != "" || !errors.Is(w, fs.ErrNotExist) {
		t.Errorf("got %q, %v", got, w.Cause())
	}
}
