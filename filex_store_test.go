package replify

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_Store(t *testing.T) {
	d := t.TempDir()
	safe := func(w *wrapper) {
		t.Helper()
		if strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
			t.Errorf("serialized response exposes a path: %s", w.JSON())
		}
	}

	name, w := FS.PutCAS(d, []byte("abc"))
	wantFSOK(t, w)
	stored := filepath.Join(d, name)
	digest := strings.ReplaceAll(name, "/", "")
	ok, w := FS.VerifyFile(stored, strings.ToUpper(digest))
	wantFSOK(t, w)
	if !ok {
		t.Error("stored file does not verify")
	}
	ok, w = FS.VerifyFile(stored, "00")
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)
	if ok || !errors.Is(w, fs.ErrInvalid) {
		t.Errorf("mismatch: %v", ok)
	}
	safe(w)
	_, w = FS.VerifyFile(stored+"x", digest)
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)

	ok, w = FS.WriteWithQuota(d, "f", []byte("data"), 1)
	wantFSFailure(t, w, 507, ReasonCodeStorageQuotaExceeded, CategoryFileUpload)
	if ok || !errors.Is(w, ErrQuotaExceeded) {
		t.Errorf("quota: %v", ok)
	}
	safe(w)
	_, w = FS.WriteWithQuota(d, "../f", nil, 100)
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)
	_, w = FS.WriteWithQuota(d, "f", []byte("data"), 100)
	wantFSOK(t, w)

	path := filepath.Join(d, "f")
	etag, w := FS.FileETag(path)
	wantFSOK(t, w)
	ok, w = FS.WriteIfMatch(path, []byte("x"), `"0-0"`)
	wantFSFailure(t, w, 412, ReasonCodeResourceVersionConflict, CategoryConcurrencyIdempotency)
	if ok || !errors.Is(w, ErrETagMismatch) {
		t.Errorf("stale: %v", ok)
	}
	safe(w)
	if data, err := os.ReadFile(path); err != nil || string(data) != "data" {
		t.Errorf("file = %q, %v", data, err)
	}
	_, w = FS.WriteIfMatch(path, []byte("new data"), etag)
	wantFSOK(t, w)
	_, w = FS.WriteIfMatch(path+"x", nil, etag)
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
}
