// Package main reads size, mode, time and checksums, and formats them.
//
// Expected: size 11, mode -rw-r--r-- (with the usual umask), MD5 and SHA-256 of
// "hello world", a humanized size and two media types.
//
// Run: go run ./examples/70_fs_metadata
package main

import (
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
	path := filepath.Join(dir, "report.json")
	if err := exutil.Done(replify.FS.WriteString(path, "hello world")); err != nil {
		return err
	}
	size, err := exutil.Value(replify.FS.FileSize(path))
	if err != nil {
		return err
	}
	mode, err := exutil.Value(replify.FS.FileMode(path))
	if err != nil {
		return err
	}
	modified, err := exutil.Value(replify.FS.FileModTime(path))
	if err != nil {
		return err
	}
	md5sum, err := exutil.Value(replify.FS.FileMD5(path)) // not tamper resistant
	if err != nil {
		return err
	}
	sha, err := exutil.Value(replify.FS.FileSHA256(path))
	if err != nil {
		return err
	}
	human, err := exutil.Value(replify.FS.HumanizeBytes(size * 1000))
	if err != nil {
		return err
	}
	mime, err := exutil.Value(replify.FS.MimeFromName(path))
	if err != nil {
		return err
	}
	unknown, err := exutil.Value(replify.FS.MimeFromName("blob"))
	if err != nil {
		return err
	}
	slogger.Info("metadata",
		slogger.Int64("size", size), slogger.String("mode", mode.String()),
		slogger.Time("modified", modified), slogger.String("md5", md5sum),
		slogger.String("sha256", sha), slogger.String("humanized", human),
		slogger.String("mime", mime), slogger.String("unknown_mime", unknown))

	v, w := replify.FS.HumanizeBytes(-1)
	exutil.Show("HumanizeBytes(-1)", v, w)
	return nil
}
