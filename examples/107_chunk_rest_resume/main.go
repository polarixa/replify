// Package main resumes an interrupted upload: the client asks the server which
// chunks are missing and sends only those. Completing is safe to retry.
//
// Expected: 409 for an early complete, chunks 1 and 3 missing, two more PUTs,
// then 200 twice and 409 for a chunk sent after completion.
//
// Run: go run ./examples/107_chunk_rest_resume
package main

import (
	"context"
	"strings"
	"time"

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

const chunkSize = 512

func run(dir string) error {
	svc, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv, client := uploadapi.Serve(svc, chunkSize)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data := []byte(strings.Repeat("x", 4*chunkSize))
	up, err := client.Create(ctx, "video.bin", data)
	if err != nil {
		return err
	}
	send := func(indices []int) error {
		for _, i := range indices {
			reply, err := client.PutChunk(ctx, up.ID, i, uploadapi.Chunk(data, up.ChunkSize, i))
			if err != nil {
				return err
			}
			uploadapi.Log("PUT chunk", reply)
		}
		return nil
	}
	if err := send([]int{0, 2}); err != nil { // the connection drops here
		return err
	}
	reply, err := client.Complete(ctx, up.ID)
	if err != nil {
		return err
	}
	uploadapi.Log("POST complete (early)", reply)

	// Later, possibly from a new client that only kept the upload ID.
	status, err := client.Status(ctx, up.ID)
	if err != nil {
		return err
	}
	slogger.Info("resume", slogger.Any("missing", status.Missing))
	if err := send(status.Missing); err != nil {
		return err
	}
	for range 2 { // the second call stands for a lost response
		if reply, err = client.Complete(ctx, up.ID); err != nil {
			return err
		}
		uploadapi.Log("POST complete", reply)
	}
	reply, err = client.PutChunk(ctx, up.ID, 0, uploadapi.Chunk(data, up.ChunkSize, 0))
	if err != nil {
		return err
	}
	uploadapi.Log("PUT after completion", reply)
	return nil
}
