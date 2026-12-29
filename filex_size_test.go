package replify

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_SizeAndPartialReads(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "f")
	_, w := FS.WriteString(path, "0123456789")
	wantFSOK(t, w)

	size, w := FS.DirSize(d)
	wantFSOK(t, w)
	u, w := FS.DiskUsage(d)
	wantFSOK(t, w)
	part, w := FS.ReadRange(path, 2, 3)
	wantFSOK(t, w)
	tail, w := FS.TailBytes(path, 2)
	wantFSOK(t, w)
	whole, w := FS.ReadBytesLimited(path, 10)
	wantFSOK(t, w)
	if size != 10 || u.Total < u.Free || string(part) != "234" || string(tail) != "89" || len(whole) != 10 {
		t.Errorf("size=%d usage=%+v part=%q tail=%q whole=%q", size, u, part, tail, whole)
	}

	data, w := FS.ReadBytesLimited(path, 9)
	wantFSFailure(t, w, 413, ReasonCodeFileTooLarge, CategoryValidation)
	if data != nil || !errors.Is(w, ErrFileTooLarge) || strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
		t.Errorf("data = %q, response %s", data, w.JSON())
	}
	_, w = FS.TailBytes(filepath.Join(d, "missing"), 0)
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	_, w = FS.ReadRange(path, -1, 1)
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)
}

func TestFS_FileETagMatchesServeFile(t *testing.T) {
	d := t.TempDir()
	for name, content := range map[string]string{"a.txt": "hello", "empty": ""} {
		path := filepath.Join(d, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		etag, w := FS.FileETag(path)
		wantFSOK(t, w)

		rec := httptest.NewRecorder()
		New().OK().File(path).ServeFile(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := rec.Header().Get("ETag"); rec.Code != http.StatusOK || got != etag {
			t.Errorf("%s: ServeFile ETag = %q (status %d), FileETag = %q", name, got, rec.Code, etag)
		}

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("If-None-Match", etag)
		cached := httptest.NewRecorder()
		New().OK().File(path).ServeFile(cached, req)
		if cached.Code != http.StatusNotModified {
			t.Errorf("%s: status with If-None-Match = %d", name, cached.Code)
		}
	}
}
