// Package main frees the space of uploads that will not finish: a client aborts
// with DELETE, and a janitor removes old chunks with CleanupOldFiles. Choose a
// maxAge longer than any upload takes; a real janitor runs on a timer.
//
// The chunk times are set back here to stand for an abandoned upload.
//
// Expected: 204 and then 404 for the aborted upload, 1 old chunk removed from
// the abandoned one, which then misses both chunks, while the fresh one keeps
// its chunk.
//
// Run: go run ./examples/110_chunk_rest_cleanup
package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/examples/internal/uploadapi"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

const (
	chunkSize = 128
	maxAge    = 24 * time.Hour
)

func run(dir string) error {
	svc, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv, client := uploadapi.Serve(svc, chunkSize)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data := []byte(strings.Repeat("y", 2*chunkSize))
	var ids []string // aborted, abandoned, fresh
	for range 3 {
		up, err := client.Create(ctx, "a.bin", data)
		if err != nil {
			return err
		}
		if _, err := client.PutChunk(ctx, up.ID, 0, uploadapi.Chunk(data, chunkSize, 0)); err != nil {
			return err
		}
		ids = append(ids, up.ID)
	}

	for range 2 {
		reply, err := client.Abort(ctx, ids[0])
		if err != nil {
			return err
		}
		uploadapi.Log("DELETE upload", reply)
	}

	old := time.Now().Add(-2 * maxAge)
	if err := os.Chtimes(filepath.Join(svc.ChunkDir(), ids[1], "0.part"), old, old); err != nil {
		return err
	}
	removed, err := exutil.Value(replify.FS.CleanupOldFiles(svc.ChunkDir(), "*.part", maxAge))
	if err != nil {
		return err
	}
	slogger.Info("janitor", slogger.Int("removed", removed))

	for i, name := range []string{"abandoned", "fresh"} {
		status, err := client.Status(ctx, ids[i+1])
		if err != nil {
			return err
		}
		slogger.Info(name, slogger.Any("missing", status.Missing))
	}
	return nil
}
