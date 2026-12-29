package replify

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestFS_Stream(t *testing.T) {
	d := t.TempDir()
	p := func(name string) string { return filepath.Join(d, name) }
	_, w := FS.CreateDir(p("src"))
	wantFSOK(t, w)
	_, w = FS.WriteString(p("src/f"), "one\ntwo\n")
	wantFSOK(t, w)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var lines []string
	collect := func(line string) error { lines = append(lines, line); return nil }
	for name, call := range map[string]func() (bool, *wrapper){
		"file":  func() (bool, *wrapper) { return FS.CopyFileContext(ctx, p("src/f"), p("x")) },
		"dir":   func() (bool, *wrapper) { return FS.CopyDirContext(ctx, p("src"), p("y")) },
		"lines": func() (bool, *wrapper) { return FS.StreamLinesContext(ctx, p("src/f"), collect) },
	} {
		ok, w := call()
		wantFSFailure(t, w, 499, ReasonCodeJobCancelled, CategorySystem)
		if ok || !errors.Is(w, context.Canceled) || strings.Contains(w.JSON(), filepath.Base(filepath.Dir(d))) {
			t.Errorf("%s: ok = %v, response %s", name, ok, w.JSON())
		}
	}

	live := context.Background()
	_, w = FS.CopyFileContext(live, p("src/f"), p("x"))
	wantFSOK(t, w)
	_, w = FS.CopyDirContext(live, p("src"), p("y"))
	wantFSOK(t, w)
	_, w = FS.StreamLinesContext(live, p("src/f"), collect)
	wantFSOK(t, w)
	var last int64
	_, w = FS.CopyFileProgress(p("src/f"), p("z"), func(done, _ int64) { last = done })
	wantFSOK(t, w)
	if len(lines) != 2 || last != 8 {
		t.Errorf("lines = %v, done = %d", lines, last)
	}
}
