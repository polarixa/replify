package sysx

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	chunkSuffix      = ".part"
	maxListedMissing = 100
)

// ErrChunksIncomplete reports that [MergeChunks] found chunks missing.
var ErrChunksIncomplete = errors.New("sysx: upload has missing chunks")

// SaveChunk stores chunk number index of an upload as
// dir/<uploadID>/<index>.part, creating the directories if needed. Saving an
// index again replaces it. The write is atomic, so a chunk is either complete
// or absent, and calls for different indices may run at the same time. This
// lets a client resume an upload by sending only what is missing.
//
// uploadID must be a single path element. The size of data, the number of
// chunks and the number of uploads are not limited: enforce limits before
// calling.
//
// Uploads that are never merged stay on disk. Reclaim their chunks with
// CleanupOldFiles(dir, "*.part", maxAge), choosing a maxAge longer than any
// upload takes. It leaves the empty upload directories, and the temporary
// files that a crash during a write can leave.
//
// Parameters:
//   - `dir`: the directory that holds all uploads; it must not be empty.
//   - `uploadID`: the identifier of this upload.
//   - `index`: the position of the chunk, from 0.
//   - `data`: the content of the chunk; it may be empty.
//
// Returns:
//
// nil on success. A bad uploadID, a negative index or an empty dir fails with
// an error matching fs.ErrInvalid, and a symbolic link in place of the upload
// directory or the chunk with [ErrPathEscape].
func SaveChunk(dir, uploadID string, index int, data []byte) error {
	if err := checkUpload(dir, uploadID); err != nil {
		return err
	}
	if index < 0 {
		return &fs.PathError{Op: "savechunk", Path: uploadID, Err: fs.ErrInvalid}
	}
	name := filepath.Join(uploadID, chunkName(index))
	if err := rejectLinks(dir, name); err != nil {
		return err
	}
	return AtomicWriteBytes(filepath.Join(dir, name), data)
}

// MergeChunks joins chunks 0 to total-1 of an upload, in that order, into the
// file dst, then DELETES the upload directory with everything in it.
//
// The chunks are streamed into a temporary file next to dst, which is synced
// and renamed over dst, so dst is either the complete upload or unchanged.
// Chunks with an index of total or more are not used and are deleted too:
// take total from a source you trust, or a smaller value truncates the file.
//
// Do not call SaveChunk or MergeChunks for the same upload while it runs.
//
// Parameters:
//   - `dir`: the directory given to [SaveChunk].
//   - `uploadID`: the identifier of the upload.
//   - `dst`: the file to create or replace. Its parent directory must exist,
//     and it must be outside the upload directory.
//   - `total`: the number of chunks; it must be positive.
//
// Returns:
//
// nil on success. If chunks are missing, also when nothing was uploaded, the
// error matches [ErrChunksIncomplete], dst is unchanged and the chunks are
// kept; its text counts the missing indices and lists the first 100. A bad
// argument matches fs.ErrInvalid. If only removing the upload directory fails,
// that error is returned although dst is already complete.
func MergeChunks(dir, uploadID, dst string, total int) error {
	if err := checkUpload(dir, uploadID); err != nil {
		return err
	}
	chunks := filepath.Join(dir, uploadID)
	// dst inside the upload directory would be deleted with it.
	if total <= 0 || dst == "" || isWithin(chunks, dst) {
		return &fs.PathError{Op: "merge", Path: dst, Err: fs.ErrInvalid}
	}
	if err := rejectLinks(dir, uploadID); err != nil {
		return err
	}
	if err := checkComplete(chunks, total); err != nil {
		return err
	}

	perm := os.FileMode(0o644)
	if info, err := os.Stat(dst); err == nil {
		perm = info.Mode().Perm()
	}
	err := replaceFile(dst, perm, func(out *os.File) error {
		for i := range total {
			if err := copyChunk(out, filepath.Join(chunks, chunkName(i))); err != nil {
				return err
			}
		}
		// The chunks are deleted next, so the result must be on disk.
		return out.Sync()
	})
	if err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dst)); err != nil {
		return err
	}
	return os.RemoveAll(chunks)
}

// checkUpload validates the arguments that name an upload.
func checkUpload(dir, uploadID string) error {
	if dir == "" || uploadID == "." || uploadID == ".." || strings.ContainsAny(uploadID, "/\\\x00") ||
		!filepath.IsLocal(uploadID) {
		return &fs.PathError{Op: "upload", Path: uploadID, Err: fs.ErrInvalid}
	}
	return nil
}

// chunkName is the file name of the chunk with the given index.
func chunkName(index int) string {
	return strconv.Itoa(index) + chunkSuffix
}

// checkComplete returns an error matching [ErrChunksIncomplete] unless dir
// holds a regular file for every index below total. Its cost depends on the
// number of files, not on total.
func checkComplete(dir string, total int) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	present := make(map[int]bool, len(entries))
	for _, entry := range entries {
		index, err := strconv.Atoi(strings.TrimSuffix(entry.Name(), chunkSuffix))
		if err == nil && index >= 0 && index < total && entry.Name() == chunkName(index) && entry.Type().IsRegular() {
			present[index] = true
		}
	}
	count := total - len(present)
	if count == 0 {
		return nil
	}
	var missing []int
	for i := 0; i < total && len(missing) < min(count, maxListedMissing); i++ {
		if !present[i] {
			missing = append(missing, i)
		}
	}
	return &fs.PathError{Op: "merge", Path: dir, Err: fmt.Errorf("%w: %d of %d, starting with %v",
		ErrChunksIncomplete, count, total, missing)}
}

// copyChunk copies the content of the file at path to w.
func copyChunk(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}
