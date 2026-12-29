// Package main copies a large file and streams the progress to the client as
// Server-Sent Events. The progress function of CopyFileProgress runs on the
// copying goroutine and must be fast, so it sends only one event per 10% to a
// channel large enough never to block. The server is in-process.
//
// A client that disconnects stops the stream, but not the copy:
// CopyFileProgress takes no context.
//
// Expected: "progress" events from 0 to 100 percent, then a "done" event with
// status 200.
//
// Run: go run ./examples/100_fs_copy_progress_sse
package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

// update is one event: the progress, or the outcome when Status is set.
type update struct {
	Percent int64 `json:"percent"`
	Status  int   `json:"status,omitempty"`
}

func run(dir string) error {
	src := filepath.Join(dir, "large.bin")
	if err := exutil.Done(replify.FS.WriteBytes(src, make([]byte, 8<<20))); err != nil {
		return err
	}
	srv := httptest.NewServer(copyHandler(src, filepath.Join(dir, "copy.bin")))
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	sc := bufio.NewScanner(res.Body)
	event := ""
	for sc.Scan() {
		name, value, ok := strings.Cut(sc.Text(), ": ")
		switch {
		case ok && name == "event":
			event = value
		case ok && name == "data":
			slogger.Info(event, slogger.String("data", value))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	equal, err := exutil.Value(replify.FS.FilesEqual(src, filepath.Join(dir, "copy.bin")))
	if err != nil {
		return err
	}
	slogger.Info("copy", slogger.Bool("equal", equal))
	return nil
}

func copyHandler(src, dst string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		// Room for the eleven progress steps and the outcome.
		updates := make(chan update, 12)
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			defer close(updates)
			last := int64(-10)
			_, w := replify.FS.CopyFileProgress(src, dst, func(done, total int64) {
				percent := int64(100)
				if total > 0 {
					percent = done * 100 / total
				}
				if step := percent / 10 * 10; step > last {
					last = step
					updates <- update{Percent: step}
				}
			})
			updates <- update{Percent: max(last, 0), Status: w.StatusCode()}
		}()
		// The files must not be in use after the handler returns.
		defer func() { <-finished }()

		stream := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
		res := replify.SSEStream(r.Context(), stream, rw, updates, func(u update) *replify.SSEEvent {
			name := "progress"
			if u.Status != 0 {
				name = "done"
			}
			return replify.NewSSEEvent().WithEvent(name).WithData(u)
		})
		if res.IsError() {
			slogger.Warn("stream ended", slogger.Err(res.Cause()))
		}
	}
}
