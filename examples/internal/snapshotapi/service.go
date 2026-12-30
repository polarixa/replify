// Package snapshotapi is a sample REST service that records snapshots of
// project directories and reports what changed, shared by the snapshot
// examples. Handlers depend on the Service interface, and FileService
// implements it with replify.FS. It is not part of the replify API.
//
// It is meant to be read and adapted. It keeps snapshots in memory and has one
// token for all projects: a real service stores them in a database and checks
// which projects each user may see.
package snapshotapi

import (
	"context"
	"net/http"
	"time"

	"github.com/polarixa/replify"
)

// Info describes a stored snapshot.
type Info struct {
	ID        string    `json:"id"`
	Files     int       `json:"files"`
	Bytes     int64     `json:"bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// Snapshot is a stored snapshot with its manifest.
type Snapshot struct {
	Info
	Manifest replify.Manifest `json:"manifest"`
}

// Service is the snapshot use case, independent of HTTP and of the storage.
// Projects are known by name; clients never give a directory.
type Service interface {
	Create(ctx context.Context, project string) (Info, error)
	// List returns the stored snapshots, oldest first.
	List(ctx context.Context, project string) ([]Info, error)
	Get(ctx context.Context, project, id string) (Snapshot, error)
	// Diff compares two snapshots. An empty to means the files as they are now.
	Diff(ctx context.Context, project, from, to string) (replify.Delta, error)
	// Export returns the current manifest as JSON. The caller closes it.
	Export(ctx context.Context, project string) (*replify.Resource, error)
	// ReadFile returns one file, named as in a manifest.
	ReadFile(ctx context.Context, project, name string) ([]byte, error)
}

// Error is a failure of the service itself. Its message is shown to clients.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errors of lookups.
var (
	ErrNoProject  = &Error{http.StatusNotFound, "project not found"}
	ErrNoSnapshot = &Error{http.StatusNotFound, "snapshot not found"}
)
