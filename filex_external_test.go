package replify_test

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

// readFile is how a caller hands a response on: the type returned by FS cannot
// be named outside replify, *replify.R can.
func readFile(path string) (string, *replify.R) {
	content, w := replify.FS.ReadString(path)
	return content, w.ReplyPtr()
}

func TestFS_ExternalCaller(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "greeting")

	ok, w := replify.FS.WriteString(path, "hello")
	if !ok || w == nil || w.IsError() || w.StatusCode() != http.StatusOK {
		t.Fatalf("WriteString = %v, %s", ok, w.JSON())
	}
	content, r := readFile(path)
	if content != "hello" || r.IsError() || r.StatusCode() != http.StatusOK {
		t.Fatalf("ReadString = %q, %s", content, r.JSON())
	}

	_, w = replify.FS.ReadString(filepath.Join(dir, "missing"))
	var pathErr *fs.PathError
	if !w.IsError() || !errors.Is(w, fs.ErrNotExist) || !errors.As(w, &pathErr) {
		t.Fatalf("missing file: %s", w.JSON())
	}
	rec := httptest.NewRecorder()
	w.WriteJSON(rec)
	body := rec.Body.String()
	if rec.Code != http.StatusNotFound || !strings.Contains(body, "FILE_NOT_FOUND") || strings.Contains(body, filepath.Base(filepath.Dir(dir))) {
		t.Errorf("response %d: %s", rec.Code, body)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
