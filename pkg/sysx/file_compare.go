package sysx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	compareChunk      = 32 << 10
	maxUniqueAttempts = 1000
)

// ErrNoUniqueName reports that [UniqueName] found every candidate taken. It
// matches fs.ErrExist with errors.Is.
var ErrNoUniqueName = fmt.Errorf("sysx: no free name: %w", fs.ErrExist)

// FilesEqual reports whether the files a and b have the same content,
// following symbolic links. Sizes are compared first, then the content in
// chunks, so large files are not loaded into memory. Names, modes and times
// are ignored.
//
// It returns an error, and false, if either path cannot be read or is not a
// regular file. The answer can be stale if a file is written meanwhile.
func FilesEqual(a, b string) (bool, error) {
	// Checked before opening, which would block on a named pipe.
	var infos [2]os.FileInfo
	for i, path := range []string{a, b} {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, &fs.PathError{Op: "compare", Path: path, Err: fs.ErrInvalid}
		}
		infos[i] = info
	}

	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()

	if infos[0].Size() != infos[1].Size() {
		return false, nil
	}

	bufA, bufB := make([]byte, compareChunk), make([]byte, compareChunk)
	for {
		na, errA := io.ReadFull(fa, bufA)
		if errA != nil && !errors.Is(errA, io.EOF) && !errors.Is(errA, io.ErrUnexpectedEOF) {
			return false, errA
		}
		nb, errB := io.ReadFull(fb, bufB)
		if errB != nil && !errors.Is(errB, io.EOF) && !errors.Is(errB, io.ErrUnexpectedEOF) {
			return false, errB
		}
		if !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		if errA != nil { // Both ended: the chunks had the same length.
			return true, nil
		}
	}
}

// UniqueName returns path if nothing exists there. Otherwise it returns the
// first free name made by inserting " (n)" before the extension, with n from 1
// to 1000: "f.txt", "f (1).txt", "f (2).txt". A leading dot does not start an
// extension. A dangling symbolic link counts as taken.
//
// It returns [ErrNoUniqueName] if all candidates are taken, and the lookup
// error if existence cannot be determined.
//
// Nothing is created or reserved, so another process can take the name before
// it is used: create the file with os.O_EXCL and retry on fs.ErrExist.
func UniqueName(path string) (string, error) {
	if path == "" {
		return "", &fs.PathError{Op: "uniquename", Path: path, Err: fs.ErrInvalid}
	}
	taken, err := exists(path)
	if err != nil {
		return "", err
	}
	if !taken {
		return path, nil
	}

	dir, name := filepath.Split(filepath.Clean(path))
	ext := filepath.Ext(name)
	if ext == name { // A name such as ".env" is all stem.
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n <= maxUniqueAttempts; n++ {
		candidate := fmt.Sprintf("%s%s (%d)%s", dir, stem, n, ext)
		taken, err := exists(candidate)
		if err != nil {
			return "", err
		}
		if !taken {
			return candidate, nil
		}
	}
	return "", &fs.PathError{Op: "uniquename", Path: path, Err: ErrNoUniqueName}
}

// exists reports whether anything, including a dangling link, is at path.
func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
