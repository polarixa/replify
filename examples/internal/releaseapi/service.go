// Package releaseapi is a sample REST service that deploys static sites,
// shared by the release examples. A release is uploaded as a zip file, and a
// "current" symbolic link selects the one that is served. Handlers depend on
// the Service interface, and FileService implements it with replify.FS. It is
// not part of the replify API.
//
// It needs symbolic links, which Windows may not allow. Switching releases is
// atomic on Unix only. The activation history is kept in memory and the service
// assumes that it is the only process writing below its root.
package releaseapi

import (
	"context"
	"io"
	"net/http"
)

// Release is a published version.
type Release struct {
	Version string `json:"version"`
	Active  bool   `json:"active"`
}

// Deployment says which release is served. Previous is what a rollback would
// switch to.
type Deployment struct {
	Current  string `json:"current"`
	Previous string `json:"previous,omitempty"`
}

// Service is the deployment use case, independent of HTTP and of the storage.
type Service interface {
	// Publish stores a zip file as a new release. It does not activate it.
	Publish(ctx context.Context, version string, archive io.Reader) (Release, error)
	List(ctx context.Context) ([]Release, error)
	// Activate switches to version. If expect is not empty, it first requires
	// that expect is the current version.
	Activate(ctx context.Context, version, expect string) (Deployment, error)
	// Rollback switches back to the version that was served before.
	Rollback(ctx context.Context) (Deployment, error)
	// Delete removes a release that is not being served.
	Delete(ctx context.Context, version string) error
	// File reads one file of a release; an empty version is the current one.
	File(ctx context.Context, version, name string) ([]byte, error)
}

// Error is a failure of the service itself. Its message is shown to clients.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errors of lookups.
var (
	ErrNoRelease   = &Error{http.StatusNotFound, "release not found"}
	ErrNotDeployed = &Error{http.StatusServiceUnavailable, "nothing is deployed"}
)
