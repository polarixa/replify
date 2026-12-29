package sysx_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// countdown is a context that is cancelled by its n-th Err call after the
// first n-1 succeed, to cancel at an exact point.
type countdown struct {
	context.Context
	left int
}

func (c *countdown) Done() <-chan struct{} { return make(chan struct{}) }

func (c *countdown) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
}

// slowReader yields one byte per delay and never ends.
type slowReader struct{ delay time.Duration }

func (s slowReader) Read(p []byte) (int, error) {
	time.Sleep(s.delay)
	p[0] = 'x'
	return 1, nil
}

func TestContextCopy_SlowReader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	var out bytes.Buffer
	n, err := sysx.ContextCopyForTest(ctx, &out, slowReader{time.Millisecond})
	if err != context.Canceled || n == 0 || n != int64(out.Len()) {
		t.Errorf("n = %d, out = %d, err = %v", n, out.Len(), err)
	}
}

func TestCopyFileContext(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	data := strings.Repeat("0123456789abcdef", 16<<10) // 256 KiB
	seed(t, src, data, 0o600)
	seed(t, dst, "old", 0o600)

	done, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sysx.CopyFileContext(done, src, dst); err != context.Canceled {
		t.Errorf("err = %v", err)
	}
	if got := contentOf(t, dst); got != "old" {
		t.Errorf("a done context changed dst: %q", got)
	}

	// Cancel after a few chunks.
	if err := sysx.CopyFileContext(&countdown{context.Background(), 4}, src, dst); err != context.Canceled {
		t.Errorf("mid-copy: %v", err)
	}
	if got := contentOf(t, dst); got == "" || len(got) >= len(data) || !strings.HasPrefix(data, got) {
		t.Errorf("partial copy has %d bytes", len(got))
	}

	live, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	for _, ctx := range []context.Context{context.Background(), live} {
		if err := sysx.CopyFileContext(ctx, src, dst); err != nil || contentOf(t, dst) != data {
			t.Errorf("full copy: %v", err)
		}
	}
	if err := sysx.CopyFileContext(live, src, src); !errors.Is(err, fs.ErrInvalid) || contentOf(t, src) != data {
		t.Errorf("onto itself: %v", err)
	}
	// A variable, because linters reject a literal nil context (SA1012).
	var noContext context.Context
	if err := sysx.CopyFileContext(noContext, src, dst); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("nil context: %v", err)
	}
}

func TestCopyDirContext(t *testing.T) {
	src := t.TempDir()
	for _, name := range []string{"a", "b", "c", "d"} {
		seed(t, filepath.Join(src, name), name, 0o600)
	}
	dst := filepath.Join(t.TempDir(), "out")
	// Enough checks to copy some, not all, of the files.
	if err := sysx.CopyDirContext(&countdown{context.Background(), 8}, src, dst); err != context.Canceled {
		t.Fatalf("err = %v", err)
	}
	copied, err := os.ReadDir(dst)
	if err != nil || len(copied) == 0 || len(copied) >= 4 {
		t.Errorf("partial tree has %d entries, %v", len(copied), err)
	}
	if err := sysx.CopyDirContext(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if copied, _ = os.ReadDir(dst); len(copied) != 4 {
		t.Errorf("full tree has %d entries", len(copied))
	}
}

func TestStreamLinesContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	seed(t, path, "1\n2\n3\n4\n5\n", 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []string
	err := sysx.StreamLinesContext(ctx, path, func(line string) error {
		got = append(got, line)
		if line == "2" {
			cancel()
		}
		return nil
	})
	if err != context.Canceled || len(got) != 2 {
		t.Errorf("got %v, %v", got, err)
	}
	// A cancellation by the last line is still reported.
	last, stop := context.WithCancel(context.Background())
	defer stop()
	err = sysx.StreamLinesContext(last, path, func(line string) error {
		if line == "5" {
			stop()
		}
		return nil
	})
	if err != context.Canceled {
		t.Errorf("cancel on last line: %v", err)
	}
	count, boom := 0, errors.New("boom")
	if err := sysx.StreamLinesContext(context.Background(), path, func(string) error { count++; return boom }); err != boom || count != 1 {
		t.Errorf("handler error: %v after %d", err, count)
	}
}

func TestCopyFileProgress(t *testing.T) {
	for _, size := range []int{0, 1, 32 << 10, 100_000} {
		d := t.TempDir()
		src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
		data := strings.Repeat("z", size)
		seed(t, src, data, 0o600)

		var calls [][2]int64
		if err := sysx.CopyFileProgress(src, dst, func(done, total int64) {
			calls = append(calls, [2]int64{done, total})
		}); err != nil {
			t.Fatal(err)
		}
		var previous int64
		for _, c := range calls {
			if c[0] < previous || c[0] > c[1] || c[1] != int64(size) {
				t.Errorf("size %d: bad progress %v", size, calls)
			}
			previous = c[0]
		}
		if want := (size+32<<10-1)/(32<<10) + 1; len(calls) != want || previous != int64(size) {
			t.Errorf("size %d: calls %v", size, calls)
		}
		if contentOf(t, dst) != data {
			t.Errorf("size %d: content differs", size)
		}
		if err := sysx.CopyFileProgress(src, filepath.Join(d, "plain"), nil); err != nil || contentOf(t, filepath.Join(d, "plain")) != data {
			t.Errorf("nil fn: %v", err)
		}
	}

	fail := func(int64, int64) { t.Error("fn called for a failed copy") }
	missing := filepath.Join(t.TempDir(), "missing")
	if err := sysx.CopyFileProgress(missing, missing+"2", fail); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing: %v", err)
	}
}
