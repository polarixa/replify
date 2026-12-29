// Package main uploads a file in chunks through a REST API: create, send each
// chunk with its checksum, read the status, complete. The server, the Service
// interface behind it and the client are in examples/internal/uploadapi. It
// runs in-process.
//
// Expected: an upload of 3 chunks, 204 for each, nothing missing, 200 on
// complete, and a stored file equal to the source.
//
// Run: go run ./examples/106_chunk_rest_upload
package main

import (
	"context"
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

const chunkSize = 1024

func run(dir string) error {
	svc, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv, client := uploadapi.Serve(svc, chunkSize)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data := []byte(strings.Repeat("replify!", 320)) // 2560 bytes
	up, err := client.Create(ctx, "report.bin", data)
	if err != nil {
		return err
	}
	slogger.Info("created", slogger.Int("chunks", up.Total), slogger.Int("chunkSize", up.ChunkSize))

	for i := range up.Total {
		reply, err := client.PutChunk(ctx, up.ID, i, uploadapi.Chunk(data, up.ChunkSize, i))
		if err != nil {
			return err
		}
		uploadapi.Log("PUT chunk", reply)
	}
	status, err := client.Status(ctx, up.ID)
	if err != nil {
		return err
	}
	slogger.Info("status", slogger.Any("missing", status.Missing))

	reply, err := client.Complete(ctx, up.ID)
	if err != nil {
		return err
	}
	uploadapi.Log("POST complete", reply)

	source := filepath.Join(dir, "source.bin")
	if err := exutil.Done(replify.FS.WriteBytes(source, data)); err != nil {
		return err
	}
	equal, err := exutil.Value(replify.FS.FilesEqual(source, svc.Path(up.ID)))
	if err != nil {
		return err
	}
	slogger.Info("stored", slogger.Bool("equalsSource", equal))
	return nil
}
