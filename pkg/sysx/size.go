package sysx

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Usage is the space of a file system, in bytes.
type Usage struct {
	Total uint64 // size of the file system
	Free  uint64 // space available to this process
	Used  uint64 // space in use; Free+Used can be less than Total because of reserved blocks
}

// ErrFileTooLarge reports that a file is larger than the caller allows.
var ErrFileTooLarge = errors.New("sysx: file is too large")

// DirSize returns the sum of the sizes of the regular files in the directory
// tree at path. Symbolic links are neither followed nor counted, and a path
// that is a link or not a directory fails with an error matching
// fs.ErrInvalid.
//
// The sum is of file lengths, not of the space used on disk: a sparse file
// counts in full and each hard link counts again. Files that disappear during
// the walk are skipped. Any other error stops it, and 0 is returned.
func DirSize(path string) (int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return 0, &fs.PathError{Op: "dirsize", Path: path, Err: fs.ErrInvalid}
	}

	var total int64
	err = filepath.WalkDir(path, func(name string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			var info fs.FileInfo
			if info, err = d.Info(); err == nil {
				total += info.Size()
			}
		}
		if errors.Is(err, fs.ErrNotExist) && name != path {
			return nil
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

// statRegular returns the FileInfo of path, following symbolic links, and
// fails unless it is a regular file. It is called before opening, which would
// block on a named pipe.
func statRegular(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	return info, nil
}

// ReadRange returns up to n bytes of the regular file at path, starting at
// offset. Fewer bytes, or none, are returned without an error if the file ends
// first. Memory grows with the bytes read, not with n.
//
// A negative offset or n fails with an error matching fs.ErrInvalid.
func ReadRange(path string, offset, n int64) ([]byte, error) {
	if offset < 0 || n < 0 {
		return nil, &fs.PathError{Op: "readrange", Path: path, Err: fs.ErrInvalid}
	}
	info, err := statRegular(path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Reading far past the end is an error on some systems.
	offset = min(offset, info.Size())
	data, err := io.ReadAll(io.NewSectionReader(f, offset, n))
	if err != nil {
		return nil, err
	}
	return data, nil
}

// ReadBytesLimited returns the content of the regular file at path if it has
// at most max bytes, and otherwise fails with an error matching
// [ErrFileTooLarge]. The limit also holds if the file grows while it is read.
//
// A negative max fails with an error matching fs.ErrInvalid.
func ReadBytesLimited(path string, max int64) ([]byte, error) {
	if max < 0 {
		return nil, &fs.PathError{Op: "read", Path: path, Err: fs.ErrInvalid}
	}
	tooLarge := &fs.PathError{Op: "read", Path: path, Err: ErrFileTooLarge}
	info, err := statRegular(path)
	if err != nil {
		return nil, err
	}
	if info.Size() > max {
		return nil, tooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(io.NewSectionReader(f, 0, max))
	if err != nil {
		return nil, err
	}
	// One more byte means that the file has grown past max.
	if int64(len(data)) == max {
		var next [1]byte
		switch n, err := f.ReadAt(next[:], max); {
		case n > 0:
			return nil, tooLarge
		case err != nil && !errors.Is(err, io.EOF):
			return nil, err
		}
	}
	return data, nil
}

// TailBytes returns the last n bytes of the regular file at path, or all of it
// if it is shorter. If n is 0 or less it returns no bytes, but path is still
// looked up, so a missing file is reported.
func TailBytes(path string, n int64) ([]byte, error) {
	info, err := statRegular(path)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return []byte{}, nil
	}
	return ReadRange(path, max(info.Size()-n, 0), n)
}

// FileETag returns a quoted ETag made from the size and modification time of
// the regular file at path, following symbolic links:
// "<size in hex>-<modtime in unix nanoseconds, hex>". It is the value that
// ServeFile of package replify sends for an uncompressed response. The content
// is not read, so a change that keeps both size and time is not detected.
func FileETag(path string) (string, error) {
	info, err := statRegular(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UnixNano()), nil
}
