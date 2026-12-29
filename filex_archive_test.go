package replify

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFS_Archive(t *testing.T) {
	d := t.TempDir()
	p := func(name string) string { return filepath.Join(d, name) }
	_, w := FS.CreateDir(p("src"))
	wantFSOK(t, w)
	data := strings.Repeat("\x00", 100_000)
	_, w = FS.WriteString(p("src/f"), data)
	wantFSOK(t, w)

	_, w = FS.ZipDir(p("src"), p("a.zip"))
	wantFSOK(t, w)
	_, w = FS.Unzip(p("a.zip"), p("out"), 0)
	wantFSOK(t, w)
	ok, w := FS.Unzip(p("a.zip"), p("capped"), 1000)
	wantFSFailure(t, w, 413, ReasonCodeFileTooLarge, CategoryValidation)
	if ok || !errors.Is(w, ErrFileTooLarge) || strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
		t.Errorf("ok = %v, response %s", ok, w.JSON())
	}

	_, w = FS.GzipFile(p("src/f"), p("f.gz"))
	wantFSOK(t, w)
	_, w = FS.GunzipFile(p("f.gz"), p("f.out"))
	wantFSOK(t, w)
	equal, w := FS.FilesEqual(p("src/f"), p("f.out"))
	wantFSOK(t, w)
	if !equal {
		t.Error("gzip round trip changed the content")
	}
	_, w = FS.GunzipFile(p("src/f"), p("bad"))
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)

	n, w := FS.CleanupOldFiles(p("out"), "*", time.Hour)
	wantFSOK(t, w)
	if n != 0 {
		t.Errorf("removed %d new files", n)
	}
}

func TestFS_GzipResource(t *testing.T) {
	src := filepath.Join(t.TempDir(), "report.csv")
	data := strings.Repeat("a,b,c\n", 10_000)
	_, w := FS.WriteString(src, data)
	wantFSOK(t, w)

	res, w := FS.GzipResource(src)
	wantFSOK(t, w)
	var buf bytes.Buffer
	n, w := FS.ResourceCopyTo(res, &buf)
	wantFSOK(t, w)
	if res.Name() != src+".gz" || res.ContentType() != MimeGZIP || res.Size() != n || n == 0 {
		t.Errorf("name %q, type %q, size %d, copied %d", res.Name(), res.ContentType(), res.Size(), n)
	}
	zr, err := gzip.NewReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil || string(got) != data {
		t.Errorf("content: %d bytes, %v", len(got), err)
	}

	temp := res.ActualPath()
	if err := res.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(temp); temp == "" || !os.IsNotExist(err) {
		t.Errorf("temporary file %q remains: %v", temp, err)
	}

	missing, w := FS.GzipResource(src + ".missing")
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	if missing != nil {
		t.Error("resource returned on failure")
	}
}
