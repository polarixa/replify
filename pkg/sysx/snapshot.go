package sysx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// FileFacts is what a [Manifest] records about one file.
type FileFacts struct {
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	SHA256  string    `json:"sha256"`
}

// Manifest describes the files of a directory tree, keyed by their paths
// relative to its root, separated by "/" on every platform.
type Manifest map[string]FileFacts

// Delta lists the keys that differ between two manifests, each list sorted.
type Delta struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
	Changed []string `json:"changed"`
}

// SnapshotDir walks dir recursively and returns the facts of every regular
// file. Symbolic links and other special files are skipped, links are not
// followed, and directories have no entry of their own.
//
// The whole manifest is held in memory, so its size grows with the number of
// files; file contents are streamed. Every file is read on every call.
//
// A snapshot is not atomic. A file that disappears during the walk is left
// out, and a file that is being written can get a size, time and hash that do
// not belong together. Do not snapshot a tree that untrusted processes change:
// a file swapped for a link during the walk is followed.
//
// Parameters:
//   - `dir`: the directory to describe. It must not be a symbolic link.
//
// Returns:
//
// The manifest, empty but not nil for a directory without files. Otherwise nil
// and an error: one matching fs.ErrNotExist if dir is missing, fs.ErrInvalid if
// it is not a directory, or the error of the first file or directory that
// cannot be read.
func SnapshotDir(dir string) (Manifest, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &fs.PathError{Op: "snapshot", Path: dir, Err: fs.ErrInvalid}
	}
	manifest := Manifest{}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			err = manifest.add(dir, path, entry)
		}
		if path != dir && errors.Is(err, fs.ErrNotExist) {
			return nil // removed while walking
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return manifest, nil
}

// add records the regular file at path, which lies below root.
func (m Manifest) add(root, path string, entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	digest, err := FileSHA256(path)
	if err != nil {
		return err
	}
	name, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	m[filepath.ToSlash(name)] = FileFacts{Size: info.Size(), ModTime: info.ModTime(), SHA256: digest}
	return nil
}

// DiffManifests compares the older manifest a with the newer manifest b. A file
// is changed only if its SHA256 differs: a new modification time alone is not a
// change. A renamed file appears as removed and added.
//
// Parameters:
//   - `a`: the older manifest; nil is empty.
//   - `b`: the newer manifest; nil is empty.
//
// Returns:
//
// The differences. Lists without entries are empty, not nil.
func DiffManifests(a, b Manifest) Delta {
	delta := Delta{Added: []string{}, Removed: []string{}, Changed: []string{}}
	for name, newer := range b {
		older, ok := a[name]
		switch {
		case !ok:
			delta.Added = append(delta.Added, name)
		case older.SHA256 != newer.SHA256:
			delta.Changed = append(delta.Changed, name)
		}
	}
	for name := range a {
		if _, ok := b[name]; !ok {
			delta.Removed = append(delta.Removed, name)
		}
	}
	slices.Sort(delta.Added)
	slices.Sort(delta.Removed)
	slices.Sort(delta.Changed)
	return delta
}
