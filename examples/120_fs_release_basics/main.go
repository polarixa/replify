// Package main deploys without HTTP: build a release in a staging directory
// with WithStaging, rename it into place and switch a "current" link with
// SwapSymlink. It needs symbolic links, which Windows may not allow, and the
// switch is atomic on Unix only.
//
// Expected: current -> releases/v1 then v2, a failed build that leaves no
// staging directory and no v3, and 409 when the link path is a directory.
//
// Run: go run ./examples/120_fs_release_basics
package main

import (
	"errors"
	"path/filepath"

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

func run(dir string) error {
	fsys := replify.FS
	releases := filepath.Join(dir, "releases")
	current := filepath.Join(dir, "current")
	if err := exutil.Done(fsys.CreateDir(releases)); err != nil {
		return err
	}
	// The staging directory has mode 0700, so publish a directory made inside.
	build := func(version string, fail error) func(string) error {
		return func(staging string) error {
			site := filepath.Join(staging, "site")
			if err := exutil.Done(fsys.CreateDir(site)); err != nil {
				return err
			}
			if err := exutil.Done(fsys.WriteString(filepath.Join(site, "index.html"), version)); err != nil {
				return err
			}
			if fail != nil {
				return fail // nothing of this build is published
			}
			return exutil.Done(fsys.Move(site, filepath.Join(releases, version)))
		}
	}

	for _, version := range []string{"v1", "v2"} {
		if err := exutil.Done(fsys.WithStaging(releases, build(version, nil))); err != nil {
			return err
		}
		// A relative target is relative to the directory of the link.
		if err := exutil.Done(fsys.SwapSymlink(current, filepath.Join("releases", version))); err != nil {
			return err
		}
		target, err := exutil.Value(fsys.ReadLink(current))
		if err != nil {
			return err
		}
		content, err := exutil.Value(fsys.ReadString(filepath.Join(current, "index.html")))
		if err != nil {
			return err
		}
		slogger.Info("deployed", slogger.String("current", filepath.ToSlash(target)),
			slogger.String("content", content))
	}

	boom := errors.New("tests failed")
	ok, w := fsys.WithStaging(releases, build("v3", boom))
	exutil.Show("WithStaging(failing build)", ok, w)
	left, err := exutil.Value(fsys.ListDir(releases))
	if err != nil {
		return err
	}
	slogger.Info("releases", slogger.Any("entries", left), slogger.Bool("causeKept", errors.Is(w, boom)))

	ok, w = fsys.SwapSymlink(releases, "releases/v1")
	exutil.Show("SwapSymlink(directory)", ok, w)
	return nil
}
