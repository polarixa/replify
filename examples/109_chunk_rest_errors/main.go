// Package main walks through the failures of the upload API and their status
// codes. None of the responses holds a server path.
//
// Expected, in order: 401, 400, 413, 404, 400, 400, 413, 422, 409
// (RESOURCE_CONFLICT), then 422 for a file that does not match its hash, after
// which every chunk is missing again.
//
// Run: go run ./examples/109_chunk_rest_errors
package main

import (
	"context"
	"net/http"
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

const chunkSize = 64

func run(dir string) error {
	svc, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv, client := uploadapi.Serve(svc, chunkSize)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data := []byte(strings.Repeat("d", 100)) // chunks of 64 and 36 bytes
	up, err := client.Create(ctx, "a.bin", data)
	if err != nil {
		return err
	}
	anonymous := client
	anonymous.Token = "wrong"
	base := "/v1/uploads/" + up.ID
	damaged := http.Header{}
	damaged.Set(uploadapi.ChecksumHeader, uploadapi.Digest([]byte("something else")))

	for _, c := range []struct {
		name, method, path, body string
		client                   uploadapi.Client
		header                   http.Header
	}{
		{"wrong token", "GET", base, "", anonymous, nil},
		{"no size", "POST", "/v1/uploads", `{"filename":"a"}`, client, nil},
		{"file too large", "POST", "/v1/uploads",
			`{"filename":"a","size":2000000,"sha256":"` + uploadapi.Digest(nil) + `"}`, client, nil},
		{"unknown upload", "GET", "/v1/uploads/..%2F..%2Fetc", "", client, nil},
		{"index out of range", "PUT", base + "/chunks/2", "x", client, nil},
		{"short chunk", "PUT", base + "/chunks/0", "x", client, nil},
		{"body over the limit", "PUT", base + "/chunks/0", strings.Repeat("d", 65), client, nil},
		{"damaged chunk", "PUT", base + "/chunks/0", strings.Repeat("d", 64), client, damaged},
		{"complete too early", "POST", base + "/complete", "", client, nil},
	} {
		reply, err := c.client.Do(ctx, c.method, c.path, []byte(c.body), c.header)
		if err != nil {
			return err
		}
		uploadapi.Log(c.name, reply)
	}

	// Each chunk is valid by itself, but the file is not the one declared.
	other := []byte(strings.Repeat("e", 100))
	for i := range up.Total {
		if _, err := client.PutChunk(ctx, up.ID, i, uploadapi.Chunk(other, chunkSize, i)); err != nil {
			return err
		}
	}
	reply, err := client.Complete(ctx, up.ID)
	if err != nil {
		return err
	}
	uploadapi.Log("wrong file", reply)
	status, err := client.Status(ctx, up.ID)
	if err != nil {
		return err
	}
	slogger.Info("start over", slogger.Any("missing", status.Missing))
	return nil
}
