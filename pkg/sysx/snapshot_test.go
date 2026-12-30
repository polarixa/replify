package sysx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

func snapshot(t *testing.T, dir string) sysx.Manifest {
	t.Helper()
	m, err := sysx.SnapshotDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSnapshotDir_Diff(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"keep": "k", "touch": "t", "edit": "aaa", "gone": "g", "sub/deep/x": "abc"} {
		seed(t, filepath.Join(dir, name), content, 0o600)
	}
	before := snapshot(t, dir)
	if len(before) != 5 {
		t.Fatalf("manifest = %v", before)
	}
	facts := before["sub/deep/x"]
	const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if facts.Size != 3 || facts.SHA256 != digest || facts.ModTime.IsZero() {
		t.Errorf("facts = %+v", facts)
	}
	if d := sysx.DiffManifests(before, snapshot(t, dir)); len(d.Added)+len(d.Removed)+len(d.Changed) != 0 || d.Added == nil {
		t.Errorf("unchanged tree: %+v", d)
	}

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "touch"), later, later); err != nil {
		t.Fatal(err)
	}
	// Same size and time as before: only the content tells them apart.
	seed(t, filepath.Join(dir, "edit"), "bbb", 0o600)
	old := before["edit"].ModTime
	if err := os.Chtimes(filepath.Join(dir, "edit"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	seed(t, filepath.Join(dir, "new/b"), "", 0o600)
	seed(t, filepath.Join(dir, "new/a"), "", 0o600)

	after := snapshot(t, dir)
	want := sysx.Delta{Added: []string{"new/a", "new/b"}, Removed: []string{"gone"}, Changed: []string{"edit"}}
	if got := sysx.DiffManifests(before, after); !reflect.DeepEqual(got, want) {
		t.Errorf("delta = %+v", got)
	}
	if d := sysx.DiffManifests(nil, after); len(d.Added) != len(after) {
		t.Errorf("from nil: %+v", d)
	}
}

func TestSnapshotDir_EmptyAndErrors(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if m := snapshot(t, dir); m == nil || len(m) != 0 {
		t.Errorf("empty dir: %v", m)
	}
	if _, err := sysx.SnapshotDir(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	file := filepath.Join(dir, "f")
	seed(t, file, "x", 0o600)
	if _, err := sysx.SnapshotDir(file); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("file: %v", err)
	}
}

func TestSnapshotDir_SkipsSymlinks(t *testing.T) {
	skipWithoutSymlinks(t)
	outside, dir := t.TempDir(), t.TempDir()
	seed(t, filepath.Join(outside, "secret"), "s", 0o600)
	seed(t, filepath.Join(dir, "real"), "r", 0o600)
	for link, target := range map[string]string{
		"dirlink": outside, "filelink": filepath.Join(outside, "secret"), "broken": "nowhere", "self": ".",
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	m := snapshot(t, dir)
	if _, ok := m["real"]; !ok || len(m) != 1 {
		t.Errorf("manifest = %v", m)
	}
	if _, err := sysx.SnapshotDir(filepath.Join(dir, "dirlink")); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("link as root: %v", err)
	}
}
