package sysx

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// CleanupOldFiles DELETES the regular files below dir, at any depth, whose base
// name matches the wildcard pattern ("*" and "?") and whose modification time
// is more than maxAge ago. Directories and symbolic links are never removed or
// followed. It returns the number of files removed.
//
// A negative maxAge, an empty dir or pattern, or a dir that is not a directory
// fails with an error matching fs.ErrInvalid, and nothing is removed for an
// error while searching. A failed removal stops the cleanup and returns the
// count so far.
func CleanupOldFiles(dir, pattern string, maxAge time.Duration) (int, error) {
	if maxAge < 0 {
		return 0, &fs.PathError{Op: "cleanup", Path: dir, Err: fs.ErrInvalid}
	}
	files, err := FindFiles(dir, pattern)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	for _, path := range files {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return removed, err
		}
		if !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := RemoveFileIfExist(path); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
