// Package main shows what the Service interface gives: a decorator adds a rule
// and logging without touching the handlers or the storage, and a fake
// implementation tests the HTTP layer without files.
//
// Expected: with the decorator, 201 for a .csv file and 415 for a .exe one, and
// a log line for each call. With the fake, 409 for complete and 500 "internal
// error" for a failure whose details stay in the server log.
//
// Run: go run ./examples/111_chunk_service_interface
package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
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

// policy accepts CSV files only and logs who is created. The embedded Service
// provides the other methods.
type policy struct{ uploadapi.Service }

func (p policy) Create(ctx context.Context, spec uploadapi.Spec) (uploadapi.Upload, error) {
	if filepath.Ext(spec.Filename) != ".csv" {
		slogger.Info("rejected", slogger.String("filename", spec.Filename))
		return uploadapi.Upload{}, &uploadapi.Error{Status: http.StatusUnsupportedMediaType, Message: "only .csv files"}
	}
	up, err := p.Service.Create(ctx, spec)
	slogger.Info("create", slogger.String("filename", spec.Filename), slogger.Bool("ok", err == nil))
	return up, err
}

// fake implements only what the test calls.
type fake struct{ uploadapi.Service }

func (fake) Complete(context.Context, string) (uploadapi.Result, error) {
	return uploadapi.Result{}, &uploadapi.Error{Status: http.StatusConflict, Message: "upload is incomplete"}
}

func (fake) Status(context.Context, string) (uploadapi.Upload, error) {
	return uploadapi.Upload{}, errors.New("database password expired")
}

func run(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	files, err := uploadapi.NewFileService(dir, uploadapi.Limits{ChunkSize: chunkSize, MaxSize: 1 << 20})
	if err != nil {
		return err
	}
	srv, client := uploadapi.Serve(policy{files}, chunkSize)
	defer srv.Close()
	for _, name := range []string{"sales.csv", "setup.exe"} {
		body := `{"filename":"` + name + `","size":1,"sha256":"` + uploadapi.Digest([]byte("a")) + `"}`
		reply, err := client.Do(ctx, "POST", "/v1/uploads", []byte(body), nil)
		if err != nil {
			return err
		}
		uploadapi.Log("POST "+name, reply)
	}

	fakeSrv, fakeClient := uploadapi.Serve(fake{}, chunkSize)
	defer fakeSrv.Close()
	for _, r := range [][2]string{{"POST", "/v1/uploads/any/complete"}, {"GET", "/v1/uploads/any"}} {
		reply, err := fakeClient.Do(ctx, r[0], r[1], nil, nil)
		if err != nil {
			return err
		}
		uploadapi.Log(r[0]+" (fake)", reply)
	}
	return nil
}
