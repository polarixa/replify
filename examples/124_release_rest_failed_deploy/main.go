// Package main shows that a failed upload publishes nothing: not a zip file, an
// entry that points outside the release, content that unpacks too large and an
// upload over the limit. Staging directories are removed and the live site
// stays as it was.
//
// Expected: 400, 400, 413, 413 and 409, then only v1 in the releases directory
// and the site still showing v1.
//
// Run: go run ./examples/124_release_rest_failed_deploy
package main

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/examples/internal/releaseapi"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) error {
	svc, err := releaseapi.NewFileService(dir)
	if err != nil {
		return err
	}
	srv, client := releaseapi.Serve(svc)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, version := range []string{"v1"} {
		if _, err := client.Publish(ctx, version, map[string]string{"index.html": "<h1>" + version + "</h1>"}); err != nil {
			return err
		}
	}
	if _, err := client.Activate(ctx, "v1", ""); err != nil {
		return err
	}

	slip, err := releaseapi.Zip(map[string]string{"index.html": "x", "../../evil.html": "x"})
	if err != nil {
		return err
	}
	bomb, err := releaseapi.Zip(map[string]string{"big.txt": strings.Repeat("0", 2<<20)}) // packs small
	if err != nil {
		return err
	}
	for _, c := range []struct {
		title, version string
		body           []byte
	}{
		{"not a zip", "v2", []byte("plain text")},
		{"zip slip", "v2", slip},
		{"unpacks too large", "v2", bomb},
		{"upload too large", "v2", make([]byte, 600<<10)},
	} {
		reply, err := client.Do(ctx, http.MethodPut, "/v1/releases/"+c.version, c.body, nil)
		if err != nil {
			return err
		}
		releaseapi.Log(c.title, reply)
	}
	reply, err := client.Publish(ctx, "v1", map[string]string{"index.html": "replaced?"})
	if err != nil {
		return err
	}
	releaseapi.Log("existing version", reply)

	entries, err := exutil.Value(replify.FS.ListDir(svc.ReleasesDir()))
	if err != nil {
		return err
	}
	outside, _ := replify.FS.FileExists(filepath.Join(dir, "evil.html")) // false: not written
	if reply, err = client.Site(ctx, ""); err != nil {
		return err
	}
	slogger.Info("afterwards", slogger.Any("releases", entries), slogger.Bool("evilWritten", outside),
		slogger.String("site", string(reply.Body)))
	return nil
}
