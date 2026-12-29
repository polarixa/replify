// Package main sends chunks in parallel, at most four at a time, and retries the
// ones that fail with a 503. A middleware makes the first try of every third
// chunk fail. Sending a chunk again is safe: it replaces the same file.
//
// Expected: 16 chunks, 6 retries, 200 on complete.
//
// Run: go run -race ./examples/108_chunk_rest_parallel
package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

const (
	chunkSize = 256
	workers   = 4
)

func run(dir string) error {
	svc, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv := httptest.NewServer(flaky(uploadapi.NewHandler(svc, uploadapi.Token, chunkSize)))
	defer srv.Close()
	client := uploadapi.Client{Base: srv.URL, Token: uploadapi.Token, HTTP: srv.Client()}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	data := []byte(strings.Repeat("abcdefgh", 16*chunkSize/8))
	up, err := client.Create(ctx, "dataset.bin", data)
	if err != nil {
		return err
	}
	var (
		wg      sync.WaitGroup
		retries atomic.Int32
		errs    = make([]error, up.Total)
		slots   = make(chan struct{}, workers)
	)
	for i := range up.Total {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			errs[i] = send(ctx, client, up.ID, i, uploadapi.Chunk(data, up.ChunkSize, i), &retries)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	slogger.Info("sent", slogger.Int("chunks", up.Total), slogger.Int("retries", int(retries.Load())))
	reply, err := client.Complete(ctx, up.ID)
	if err != nil {
		return err
	}
	uploadapi.Log("POST complete", reply)
	return nil
}

// send tries a chunk up to four times, waiting longer each time.
func send(ctx context.Context, c uploadapi.Client, id string, i int, chunk []byte, retries *atomic.Int32) error {
	backoff := 10 * time.Millisecond
	for attempt := 1; ; attempt++ {
		reply, err := c.PutChunk(ctx, id, i, chunk)
		switch {
		case err != nil:
			return err
		case reply.Status == http.StatusNoContent:
			return nil
		case reply.Status < http.StatusInternalServerError || attempt == 4:
			return errors.New("chunk " + strconv.Itoa(i) + ": " + http.StatusText(reply.Status))
		}
		retries.Add(1)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
			backoff *= 2
		}
	}
}

// flaky answers 503 to the first try of the chunks 0, 3, 6 and so on.
func flaky(next http.Handler) http.Handler {
	var seen sync.Map
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if _, name, found := strings.Cut(r.URL.Path, "/chunks/"); found {
			if i, err := strconv.Atoi(name); err == nil && i%3 == 0 {
				if _, again := seen.LoadOrStore(i, true); !again {
					http.Error(rw, "busy", http.StatusServiceUnavailable)
					return
				}
			}
		}
		next.ServeHTTP(rw, r)
	})
}
