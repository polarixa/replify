package sysx

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/polarixa/replify/pkg/match"
)

// WalkDir walks the directory tree rooted at root, calling fn for root and for
// every entry below it, in lexical order within each directory. It behaves as
// filepath.WalkDir does, including the handling of fs.SkipDir and fs.SkipAll,
// and symbolic links are reported but never followed. Unlike filepath.WalkDir,
// an existing root that is not a directory, a symbolic link to a directory
// included, is an error that matches syscall.ENOTDIR and fn is not called. A
// root that cannot be looked up is passed to fn with its error. fn must not be
// nil.
func WalkDir(root string, fn fs.WalkDirFunc) error {
	if info, err := os.Lstat(root); err == nil && !info.IsDir() {
		return &fs.PathError{Op: "walk", Path: root, Err: syscall.ENOTDIR}
	}
	return filepath.WalkDir(root, fn)
}

// Glob returns the paths that match pattern, using the syntax and ordering of
// filepath.Glob. No match is an empty, non-nil slice and no error. A malformed
// pattern returns filepath.ErrBadPattern. As with filepath.Glob, errors reading
// directories are ignored.
func Glob(pattern string) ([]string, error) {
	paths, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	if paths == nil {
		paths = []string{}
	}
	return paths, nil
}

// FindFiles returns the sorted paths of the regular files below root whose base
// name matches pattern, a case-sensitive pkg/match wildcard in which "*" is any
// run of characters and "?" is one character. Directories and symbolic links
// are not returned, and links are not followed. An empty root or pattern is an
// error that matches fs.ErrInvalid, and root must be a directory, as for
// WalkDir. The first error, such as an unreadable directory, stops the search
// and is returned with the matches found so far.
func FindFiles(root, pattern string) ([]string, error) {
	found := []string{}
	if root == "" || pattern == "" {
		return found, &fs.PathError{Op: "find", Path: root, Err: fs.ErrInvalid}
	}
	err := WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type().IsRegular() && match.Match(entry.Name(), pattern) {
			found = append(found, path)
		}
		return nil
	})
	// Lexical order per directory is not the lexical order of whole paths.
	slices.Sort(found)
	return found, err
}
