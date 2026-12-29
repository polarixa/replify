package replify

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_Chunks(t *testing.T) {
	d := t.TempDir()
	dir, dst := filepath.Join(d, "uploads"), filepath.Join(d, "out")

	_, w := FS.SaveChunk(dir, "../evil", 0, []byte("x"))
	wantFSFailure(t, w, 400, ReasonCodeInvalidRequest, CategoryValidation)

	_, w = FS.SaveChunk(dir, "up", 2, []byte("c"))
	wantFSOK(t, w)
	_, w = FS.SaveChunk(dir, "up", 0, []byte("a"))
	wantFSOK(t, w)

	ok, w := FS.MergeChunks(dir, "up", dst, 3)
	wantFSFailure(t, w, 409, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency)
	if ok || !errors.Is(w, ErrChunksIncomplete) {
		t.Errorf("ok = %v, cause = %v", ok, w.Cause())
	}
	var pathErr *fs.PathError
	if !errors.As(w, &pathErr) || !strings.Contains(pathErr.Err.Error(), "[1]") {
		t.Errorf("server code cannot read the missing indices: %v", pathErr)
	}
	for _, leak := range []string{"[1]", "1 of 3", filepath.Base(filepath.Dir(d))} {
		if strings.Contains(w.JSON(), leak) {
			t.Errorf("serialized response holds %q: %s", leak, w.JSON())
		}
	}
	if _, err := os.Stat(dst); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("dst was created: %v", err)
	}

	_, w = FS.SaveChunk(dir, "up", 1, []byte("b"))
	wantFSOK(t, w)
	_, w = FS.MergeChunks(dir, "up", dst, 3)
	wantFSOK(t, w)
	got, w := FS.ReadString(dst)
	wantFSOK(t, w)
	if got != "abc" {
		t.Errorf("merged = %q", got)
	}
}
