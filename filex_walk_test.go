package replify

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_Walk(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "sub", "deep", "a.txt")
	wantFSOK(t, second(FS.AtomicWriteBytes(file, []byte("a"))))
	missing := filepath.Join(root, "missing")

	// visit propagates the error the walk reports, as most callbacks do.
	visit := func(_ string, _ fs.DirEntry, err error) error { return err }
	walk := func(dir string) *wrapper {
		_, w := FS.WalkDir(dir, visit)
		return w
	}
	find := func(dir, pattern string) *wrapper {
		_, w := FS.FindFiles(dir, pattern)
		return w
	}

	tests := []struct {
		name     string
		response *wrapper
		status   int
		code     ReasonCode
		category ReasonCategory
	}{
		{"walk", walk(root), 200, "", ""},
		{"walk missing root", walk(missing), 404, ReasonCodeFileNotFound, CategoryResourceLifecycle},
		{"walk file as root", walk(file), 400, ReasonCodeInvalidRequest, CategoryValidation},
		{"glob", second(FS.Glob(filepath.Join(root, "*"))), 200, "", ""},
		{"glob no matches", second(FS.Glob(filepath.Join(root, "*.zip"))), 200, "", ""},
		{"glob invalid pattern", second(FS.Glob("[")), 400, ReasonCodeInvalidRequest, CategoryValidation},
		{"find", find(root, "*.txt"), 200, "", ""},
		{"find no matches", find(root, "*.zip"), 200, "", ""},
		{"find empty root", find("", "*"), 400, ReasonCodeInvalidRequest, CategoryValidation},
		{"find empty pattern", find(root, ""), 400, ReasonCodeInvalidRequest, CategoryValidation},
		{"find missing root", find(missing, "*"), 404, ReasonCodeFileNotFound, CategoryResourceLifecycle},
		{"find file as root", find(file, "*"), 400, ReasonCodeInvalidRequest, CategoryValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.status == 200 {
				wantFSOK(t, tt.response)
				return
			}
			wantFSFailure(t, tt.response, tt.status, tt.code, tt.category)
			if strings.Contains(tt.response.JSON(), filepath.Base(filepath.Dir(root))) {
				t.Errorf("path leaked: %s", tt.response.JSON())
			}
		})
	}

	found, w := FS.FindFiles(root, "*.txt")
	wantFSOK(t, w)
	if len(found) != 1 || found[0] != file {
		t.Errorf("FindFiles = %v", found)
	}
	if ok, w := FS.WalkDir(root, visit); !ok || w.IsError() {
		t.Errorf("WalkDir = %v, %d", ok, w.StatusCode())
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "link")); err != nil {
		return // symbolic links are not available
	}
	if found, _ := FS.FindFiles(root, "*.txt"); len(found) != 1 {
		t.Errorf("FindFiles followed a link: %v", found)
	}
}
