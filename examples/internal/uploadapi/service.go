// Package uploadapi is a sample REST service for chunked, resumable uploads,
// shared by the chunk examples. Handlers depend on the Service interface, and
// FileService implements it with replify.FS. It is not part of the replify API.
//
// It is meant to be read and adapted. It keeps the upload records in memory and
// serves one process: a real service stores them in a database, identifies
// users and limits how many uploads each may open.
package uploadapi

import (
	"context"
	"net/http"
)

// Spec is what a client declares when it starts an upload.
type Spec struct {
	Filename string `json:"filename"` // metadata only, never used as a path
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"` // of the whole file
}

// Upload describes an upload in progress.
type Upload struct {
	ID        string `json:"id"`
	ChunkSize int    `json:"chunk_size"`
	Total     int    `json:"total_chunks"`
	Missing   []int  `json:"missing"`
	Completed bool   `json:"completed"`
}

// Result describes an assembled file.
type Result struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}

// Service is the upload use case, independent of HTTP and of the storage.
type Service interface {
	Create(ctx context.Context, spec Spec) (Upload, error)
	// PutChunk stores one chunk. digest is its SHA-256, or "" to skip the check.
	PutChunk(ctx context.Context, id string, index int, data []byte, digest string) error
	Status(ctx context.Context, id string) (Upload, error)
	// Complete assembles the file. Calling it again returns the same Result.
	Complete(ctx context.Context, id string) (Result, error)
	Abort(ctx context.Context, id string) error
}

// Error is a failure of the service itself. Its message is shown to clients.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errors that do not depend on the request.
var (
	ErrNotFound = &Error{http.StatusNotFound, "upload not found"}
	ErrChecksum = &Error{http.StatusUnprocessableEntity, "checksum mismatch"}
)
