package exutil

import (
	"os"

	"github.com/polarixa/replify/pkg/slogger"
)

// Response is what these helpers need from the response of a replify.FS method.
// External code cannot name that type, but it can use it through an interface.
type Response interface {
	error
	IsError() bool
	StatusCode() int
	Message() string
}

// Value turns the result of a replify.FS method into the usual Go pair. The
// error is nil when the response succeeded.
func Value[T any](v T, r Response) (T, error) {
	if r.IsError() {
		return v, r
	}
	return v, nil
}

// Done is Value for a result that only says whether the operation succeeded.
func Done[T any](v T, r Response) error {
	_, err := Value(v, r)
	return err
}

// Show logs the answer and response of a call. It is for failures that an
// example expects, so it does not return them.
func Show(call string, v any, r Response) {
	slogger.Info(call,
		slogger.Any("result", v),
		slogger.Int("status", r.StatusCode()),
		slogger.String("message", r.Message()))
}

// InTempDir runs fn with a new temporary directory and removes it afterwards.
func InTempDir(fn func(dir string) error) (err error) {
	dir, err := os.MkdirTemp("", "replify-fs-*")
	if err != nil {
		return err
	}
	defer func() {
		if rmErr := os.RemoveAll(dir); err == nil {
			err = rmErr
		}
	}()
	return fn(dir)
}
