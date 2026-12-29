package sysx_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

func TestPutCAS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	sum := sha256.Sum256([]byte("payload"))
	digest := hex.EncodeToString(sum[:])

	name, err := sysx.PutCAS(dir, []byte("payload"))
	if err != nil || name != digest[:2]+"/"+digest[2:] {
		t.Fatalf("PutCAS = %q, %v", name, err)
	}
	target := filepath.Join(dir, name)
	if got := contentOf(t, target); got != "payload" {
		t.Errorf("content = %q", got)
	}

	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(target, old, old); err != nil {
		t.Fatal(err)
	}
	again, err := sysx.PutCAS(dir, []byte("payload"))
	if err != nil || again != name {
		t.Fatalf("second PutCAS = %q, %v", again, err)
	}
	if modified, err := sysx.FileModTime(target); err != nil || !modified.Equal(old) {
		t.Errorf("stored file was written again: %v, %v", modified, err)
	}

	empty, err := sysx.PutCAS(dir, nil)
	if err != nil || empty == name {
		t.Errorf("empty = %q, %v", empty, err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := sysx.PutCAS(dir, []byte("payload")); !errors.Is(err, fs.ErrExist) {
		t.Errorf("directory in the way: %v", err)
	}
	if _, err := sysx.PutCAS("", nil); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty dir: %v", err)
	}
}

func TestVerifyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	seed(t, path, "abc", 0o600)
	const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	for expected, want := range map[string]bool{digest: true, strings.ToUpper(digest): true, "": false, digest[1:]: false, "zz": false} {
		if ok, err := sysx.VerifyFile(path, expected); err != nil || ok != want {
			t.Errorf("VerifyFile(%q) = %v, %v", expected, ok, err)
		}
	}
	if ok, err := sysx.VerifyFile(path+"x", digest); ok || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v, %v", ok, err)
	}
}

func TestWriteWithQuota(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "uploads")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sysx.WriteWithQuota(dir, "sub/a", []byte("12345"), 10); err != nil {
		t.Fatal(err)
	}
	if err := sysx.WriteWithQuota(dir, "b", []byte("12345"), 10); err != nil {
		t.Fatalf("exactly at the quota: %v", err)
	}
	// Over the quota: a new file and a replacement, both untouched.
	for _, name := range []string{"c", "b"} {
		if err := sysx.WriteWithQuota(dir, name, []byte("x"), 10); !errors.Is(err, sysx.ErrQuotaExceeded) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if contentOf(t, filepath.Join(dir, "b")) != "12345" {
		t.Error("file changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "c")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("c was created: %v", err)
	}

	for _, name := range []string{"", ".", "..", "../evil", "a/../../evil", filepath.Join(root, "evil")} {
		if err := sysx.WriteWithQuota(dir, name, []byte("x"), 100); !errors.Is(err, sysx.ErrUnsafePath) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "evil")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("a traversal name wrote outside dir")
	}
	if err := sysx.WriteWithQuota(dir, "a", nil, -1); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("negative quota: %v", err)
	}
	if err := sysx.WriteWithQuota(filepath.Join(root, "missing"), "a", nil, 1); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing dir: %v", err)
	}
}

func TestWriteWithQuota_Symlinks(t *testing.T) {
	skipWithoutSymlinks(t)
	outside, dir := t.TempDir(), t.TempDir()
	seed(t, filepath.Join(outside, "f"), "keep", 0o600)
	for link, target := range map[string]string{"d": outside, "f": filepath.Join(outside, "f")} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"d/new", "d/f", "f"} {
		if err := sysx.WriteWithQuota(dir, name, []byte("x"), 100); !errors.Is(err, sysx.ErrPathEscape) {
			t.Errorf("%q: %v", name, err)
		}
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 || contentOf(t, filepath.Join(outside, "f")) != "keep" {
		t.Errorf("outside changed: %v, %v", entries, err)
	}
}

func TestWriteIfMatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	seed(t, path, "v1", 0o600)
	etag, err := sysx.FileETag(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stale := range []string{"", "*", "W/" + etag, `"0-0"`} {
		if err := sysx.WriteIfMatch(path, []byte("x"), stale); !errors.Is(err, sysx.ErrETagMismatch) {
			t.Errorf("%q: %v", stale, err)
		}
	}
	if err := sysx.WriteIfMatch(path, []byte("version 2"), etag); err != nil {
		t.Fatal(err)
	}
	if err := sysx.WriteIfMatch(path, []byte("x"), etag); !errors.Is(err, sysx.ErrETagMismatch) {
		t.Errorf("old etag: %v", err)
	}
	if got := contentOf(t, path); got != "version 2" {
		t.Errorf("content = %q", got)
	}
	missing := path + "x"
	if err := sysx.WriteIfMatch(missing, []byte("x"), etag); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Error("missing file was created")
	}
}
