package replify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_Release(t *testing.T) {
	d := t.TempDir()
	link := filepath.Join(d, "current")
	symlink(t, "v0", link)

	ok, w := FS.WithStaging(d, func(staging string) error {
		if err := os.Rename(staging, filepath.Join(d, "v1")); err != nil {
			return err
		}
		_, w := FS.SwapSymlink(link, "v1")
		wantFSOK(t, w)
		return nil
	})
	wantFSOK(t, w)
	target, w := FS.ReadLink(link)
	wantFSOK(t, w)
	if !ok || target != "v1" {
		t.Errorf("ok = %v, target = %q", ok, target)
	}

	boom := errors.New("secret detail")
	ok, w = FS.WithStaging(d, func(string) error { return boom })
	if ok || !w.IsError() || !errors.Is(w, boom) || strings.Contains(w.JSON(), "secret") {
		t.Errorf("ok = %v, response = %s", ok, w.JSON())
	}
	_, w = FS.SwapSymlink(d, "v1")
	wantFSFailure(t, w, 409, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle)
}
