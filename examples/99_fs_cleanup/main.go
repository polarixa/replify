// Package main deletes old files with CleanupOldFiles. It DELETES: give it only
// a directory that your program owns, and a narrow pattern. It searches
// subdirectories too, and never removes directories or links.
//
// Expected: 2 files removed, the new log and the old text file kept, and 400
// for a negative age.
//
// Run: go run ./examples/99_fs_cleanup
package main

import (
	"path/filepath"
	"time"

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
	logs := filepath.Join(dir, "logs")
	if err := exutil.Done(fsys.CreateDir(filepath.Join(logs, "archive"))); err != nil {
		return err
	}

	lastWeek := time.Now().Add(-7 * 24 * time.Hour)
	files := []struct {
		name string
		old  bool
	}{{"old.log", true}, {"archive/older.log", true}, {"today.log", false}, {"notes.txt", true}}
	for _, file := range files {
		path := filepath.Join(logs, file.name)
		if err := exutil.Done(fsys.WriteString(path, file.name)); err != nil {
			return err
		}
		if file.old {
			if err := exutil.Done(fsys.Chtimes(path, lastWeek, lastWeek)); err != nil {
				return err
			}
		}
	}

	removed, err := exutil.Value(fsys.CleanupOldFiles(logs, "*.log", 48*time.Hour))
	if err != nil {
		return err
	}
	slogger.Info("cleanup", slogger.Int("removed", removed))
	for _, file := range files {
		found, _ := fsys.FileExists(filepath.Join(logs, file.name))
		slogger.Info(file.name, slogger.Bool("kept", found))
	}

	removed, w := fsys.CleanupOldFiles(logs, "*", -time.Hour)
	exutil.Show("CleanupOldFiles(negative age)", removed, w)
	return nil
}
