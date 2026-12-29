package sysx_test

import (
	"bytes"
	"errors"
	"io/fs"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// split cuts data into chunks of at most size bytes.
func split(data []byte, size int) [][]byte {
	var chunks [][]byte
	for len(data) > size {
		chunks, data = append(chunks, data[:size]), data[size:]
	}
	return append(chunks, data)
}

func source(n int) []byte {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(rand.IntN(256))
	}
	return data
}

func TestChunks_OutOfOrderAndResume(t *testing.T) {
	root := t.TempDir()
	dir, dst := filepath.Join(root, "uploads"), filepath.Join(root, "out.bin")
	data := source(100_003)
	chunks := split(data, 4096) // 25 chunks, so names do not sort numerically
	seed(t, dst, "old", 0o600)

	order := rand.Perm(len(chunks))
	for _, i := range order[:len(order)/2] { // the upload is interrupted here
		if err := sysx.SaveChunk(dir, "up-1", i, chunks[i]); err != nil {
			t.Fatal(err)
		}
	}
	err := sysx.MergeChunks(dir, "up-1", dst, len(chunks))
	if !errors.Is(err, sysx.ErrChunksIncomplete) || !strings.Contains(err.Error(), "13 of 25") {
		t.Fatalf("partial upload: %v", err)
	}
	if contentOf(t, dst) != "old" {
		t.Error("dst changed")
	}

	// Resume, including a repeated chunk.
	for _, i := range append(order[len(order)/2:], order[0]) {
		if err := sysx.SaveChunk(dir, "up-1", i, chunks[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := sysx.MergeChunks(dir, "up-1", dst, len(chunks)); err != nil {
		t.Fatal(err)
	}
	if got := contentOf(t, dst); !bytes.Equal([]byte(got), data) {
		t.Errorf("merged %d bytes, want %d", len(got), len(data))
	}
	if info, err := os.Stat(dst); err != nil || info.Mode().Perm()&0o077 != 0 && info.Mode().Perm() != 0o666 {
		t.Errorf("mode of the replaced file was not kept: %v, %v", info.Mode(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "up-1")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("chunk directory remains: %v", err)
	}
	if left, err := os.ReadDir(root); err != nil || len(left) != 2 {
		t.Errorf("temporary files remain: %v, %v", left, err)
	}
}

func TestChunks_Concurrent(t *testing.T) {
	root := t.TempDir()
	data := source(64 << 10)
	chunks := split(data, 1024)
	var wg sync.WaitGroup
	for i := range chunks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := sysx.SaveChunk(root, "up", i, chunks[i]); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	dst := filepath.Join(root, "out")
	if err := sysx.MergeChunks(root, "up", dst, len(chunks)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal([]byte(contentOf(t, dst)), data) {
		t.Error("content differs")
	}
}

func TestChunks_InvalidArguments(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "uploads")
	dst := filepath.Join(root, "out")
	for _, id := range []string{"", ".", "..", "../x", "a/b", `a\b`, "/abs", "a\x00"} {
		if err := sysx.SaveChunk(dir, id, 0, []byte("x")); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("SaveChunk(%q) = %v", id, err)
		}
		if err := sysx.MergeChunks(dir, id, dst, 1); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("MergeChunks(%q) = %v", id, err)
		}
	}
	if left, err := os.ReadDir(root); err != nil || len(left) != 0 {
		t.Errorf("something was written: %v, %v", left, err)
	}
	if err := sysx.SaveChunk(dir, "a..b", 0, nil); err != nil {
		t.Errorf("dots inside a name: %v", err)
	}
	if err := sysx.SaveChunk(dir, "up", -1, nil); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("negative index: %v", err)
	}
	if err := sysx.SaveChunk("", "up", 0, nil); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("empty dir: %v", err)
	}
	for _, total := range []int{0, -1} {
		if err := sysx.MergeChunks(dir, "a..b", dst, total); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("total %d: %v", total, err)
		}
	}
	inside := filepath.Join(dir, "a..b", "out")
	if err := sysx.MergeChunks(dir, "a..b", inside, 1); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("dst inside the upload: %v", err)
	}
	// A huge total must not cost memory or time.
	start := time.Now()
	if err := sysx.MergeChunks(dir, "none", dst, math.MaxInt); !errors.Is(err, sysx.ErrChunksIncomplete) || len(err.Error()) > 2000 {
		t.Errorf("huge total: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("huge total is slow")
	}
}

func TestChunks_Symlinks(t *testing.T) {
	skipWithoutSymlinks(t)
	outside, dir := t.TempDir(), t.TempDir()
	seed(t, filepath.Join(outside, "0.part"), "keep", 0o600)
	if err := os.Symlink(outside, filepath.Join(dir, "up")); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		sysx.SaveChunk(dir, "up", 0, []byte("x")),
		sysx.MergeChunks(dir, "up", filepath.Join(dir, "out"), 1),
	} {
		if !errors.Is(err, sysx.ErrPathEscape) {
			t.Errorf("err = %v", err)
		}
	}
	if contentOf(t, filepath.Join(outside, "0.part")) != "keep" {
		t.Error("outside changed")
	}
}

func TestChunks_OrphanReclaim(t *testing.T) {
	dir := t.TempDir()
	if err := sysx.SaveChunk(dir, "abandoned", 0, []byte("x")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "abandoned", "0.part"), old, old); err != nil {
		t.Fatal(err)
	}
	if n, err := sysx.CleanupOldFiles(dir, "*.part", time.Minute); n != 1 || err != nil {
		t.Errorf("removed %d, %v", n, err)
	}
}
