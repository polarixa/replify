package sysx

import (
	"archive/zip"
	"compress/flate"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrCorruptArchive reports data that is not a readable gzip or zip archive.
// It matches fs.ErrInvalid with errors.Is.
var ErrCorruptArchive = fmt.Errorf("sysx: corrupt or unsupported archive: %w", fs.ErrInvalid)

// GzipFile compresses the regular file src into dst in gzip format, streaming
// it, so the file is not loaded into memory. A symbolic link at src is followed.
//
// The output goes to a temporary file next to dst, which is renamed over dst
// only when compression succeeds. On failure dst is left as it was. A symbolic
// link at dst is replaced, not written through. The data is not synced to disk,
// so a crash can lose it.
//
// Parameters:
//   - `src`: the file to compress.
//   - `dst`: the gzip file to create or replace. Its parent directory must
//     exist, and it must not be the same file as src.
//
// Returns:
//
// nil on success. It returns an error matching fs.ErrInvalid if src is not a
// regular file or dst is src, and otherwise the file system error, such as one
// matching fs.ErrNotExist. dst gets the permission bits of src.
//
// Example:
//
//	err := sysx.GzipFile("app.log", "app.log.gz")
func GzipFile(src, dst string) error {
	return transformFile(src, dst, func(w io.Writer, r *os.File) error {
		return gzipStream(w, r)
	})
}

// GunzipFile decompresses the gzip file src into dst, streaming it. Concatenated
// gzip members are decompressed into one file.
//
// dst is replaced as by [GzipFile]: only on success, and without syncing to
// disk. The size of the result is not limited, so do not use GunzipFile on
// untrusted data without checking the free space.
//
// Parameters:
//   - `src`: the gzip file to read.
//   - `dst`: the file to create or replace. Its parent directory must exist, and
//     it must not be the same file as src.
//
// Returns:
//
// nil on success. Data that is not valid gzip, is truncated or fails its
// checksum gives an error matching [ErrCorruptArchive]. Other errors are those
// of [GzipFile]. dst gets the permission bits of src.
//
// Example:
//
//	err := sysx.GunzipFile("app.log.gz", "app.log")
//	if errors.Is(err, sysx.ErrCorruptArchive) {
//	    // the upload is damaged
//	}
func GunzipFile(src, dst string) error {
	return transformFile(src, dst, func(w io.Writer, r *os.File) error {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return archiveError(err)
		}
		if _, err := io.Copy(w, zr); err != nil {
			return archiveError(err)
		}
		return archiveError(zr.Close())
	})
}

// GzipResource compresses the regular file srcPath into a [Resource] backed by a
// file in the system temporary directory. The source is streamed and is not
// changed.
//
// The resource has the content type [MimeGZIP], its size is the compressed size,
// and it is positioned at the start. Its name is srcPath+".gz", including any
// directory, so pass it through filepath.Base before showing it to a client.
//
// Parameters:
//   - `srcPath`: the file to compress.
//
// Returns:
//
// The resource, which the caller must Close to delete the temporary file. On
// failure it is nil, and the error matches fs.ErrInvalid if srcPath is not a
// regular file.
//
// Example:
//
//	res, err := sysx.GzipResource("report.csv")
//	if err != nil {
//	    return err
//	}
//	defer res.Close()
//	_, err = res.CopyTo(dst)
func GzipResource(srcPath string) (*Resource, error) {
	if _, err := statRegular(srcPath); err != nil {
		return nil, err
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return nil, err
	}
	defer src.Close()

	r, err := NewResource().
		WithName(srcPath + ".gz").
		WithContentType(MimeGZIP).
		FromTempFile(func(w io.Writer) error { return gzipStream(w, src) })
	if err != nil {
		return nil, err
	}
	return r, nil
}

// ZipDir writes the tree below the directory src into the zip file dst. Entry
// names are relative to src and use "/". Directories have entries of their own,
// so empty ones are kept. Files are deflated, and each entry records the mode and
// modification time.
//
// Symbolic links and other special files are SKIPPED without an error. A dst
// inside src is not added to itself. An error on any file or directory stops the
// archiving.
//
// dst is replaced only on success, through a temporary file next to it, and is
// not synced to disk.
//
// Parameters:
//   - `src`: the directory to archive. It must not be a symbolic link.
//   - `dst`: the zip file to create or replace. Its parent directory must exist.
//
// Returns:
//
// nil on success. It returns an error matching fs.ErrInvalid if src is a link or
// not a directory. dst gets the read and write bits of the mode of src.
//
// Example:
//
//	err := sysx.ZipDir("site", "site.zip")
func ZipDir(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &fs.PathError{Op: "zip", Path: src, Err: fs.ErrInvalid}
	}
	old, _ := os.Stat(dst) // nil if there is no previous archive to leave out

	return replaceFile(dst, info.Mode().Perm()&0o666, func(out *os.File) error {
		self, err := out.Stat()
		if err != nil {
			return err
		}
		zw := zip.NewWriter(out)
		err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
			if err != nil || path == src {
				return err
			}
			if !d.IsDir() && !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if os.SameFile(info, self) || (old != nil && os.SameFile(info, old)) {
				return nil
			}
			return addEntry(zw, src, path, info)
		})
		if err != nil {
			return err
		}
		return zw.Close()
	})
}

// addEntry writes to zw the entry for the regular file or directory at path, with
// its name taken relative to root. info describes path.
func addEntry(zw *zip.Writer, root, path string, info fs.FileInfo) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = filepath.ToSlash(rel)
	if info.IsDir() {
		header.Name += "/"
	} else {
		header.Method = zip.Deflate
	}
	w, err := zw.CreateHeader(header)
	if err != nil || info.IsDir() {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// Unzip extracts the zip file src into the directory dstDir, creating it if
// needed and REPLACING files that exist.
//
// All names are checked with [SafeJoin] before anything is written: an entry
// such as "../x" or "/x" fails with [ErrUnsafePath] and nothing is extracted.
// An entry whose path goes through a symbolic link already in dstDir fails with
// [ErrPathEscape]. dstDir itself may be a link, except that a "./" entry in the
// archive then fails the same way. Entries that are links or special files are
// skipped. Do not extract into a directory that others can change during the
// call.
//
// maxBytes limits the total uncompressed size. An archive that declares more is
// refused before anything is written, and the bytes are also counted while
// extracting. The number of entries is not limited, so maxBytes does not bound
// the number of files or directories created.
//
// Extraction is not atomic: after a failure, the files and directories already
// extracted remain. Each file is written through a temporary file, so none is
// left partly written by a returned error, but nothing is synced to disk. Files
// keep their permission bits, without write access for group and others and
// always readable by the owner; directories are created with 0755 before the
// umask.
//
// Parameters:
//   - `src`: the zip file.
//   - `dstDir`: the directory to extract into; it must not be empty.
//   - `maxBytes`: the limit on the uncompressed size, or 0 for no limit.
//
// Returns:
//
// nil on success. Errors to test with errors.Is:
//   - fs.ErrInvalid: maxBytes is negative, dstDir is empty or src is not a
//     regular file. [ErrUnsafePath] and [ErrCorruptArchive] match it too.
//   - [ErrUnsafePath]: an entry has a name that is not a plain relative path.
//   - [ErrPathEscape]: an entry goes through a link; it matches
//     fs.ErrPermission.
//   - [ErrFileTooLarge]: the content exceeds maxBytes.
//   - [ErrCorruptArchive]: src cannot be read as a zip file, or an entry is
//     damaged or uses an unsupported compression method.
//
// Other file system errors are returned as they are.
//
// Example:
//
//	err := sysx.Unzip("upload.zip", "work", 100<<20)
//	if errors.Is(err, sysx.ErrFileTooLarge) {
//	    // refuse the upload
//	}
func Unzip(src, dstDir string, maxBytes int64) error {
	if maxBytes < 0 || dstDir == "" {
		return &fs.PathError{Op: "unzip", Path: src, Err: fs.ErrInvalid}
	}
	if _, err := statRegular(src); err != nil {
		return err
	}
	zr, err := zip.OpenReader(src)
	if errors.Is(err, zip.ErrInsecurePath) { // Only with GODEBUG=zipinsecurepath=0.
		zr.Close()
		return &fs.PathError{Op: "unzip", Path: src, Err: ErrUnsafePath}
	}
	if err != nil {
		return archiveError(err)
	}
	defer zr.Close()

	tooLarge := &fs.PathError{Op: "unzip", Path: src, Err: ErrFileTooLarge}
	var declared uint64
	for _, entry := range zr.File {
		path, err := SafeJoin(dstDir, filepath.FromSlash(entry.Name))
		if err == nil && path == filepath.Clean(dstDir) && !entry.FileInfo().IsDir() {
			err = ErrUnsafePath
		}
		if err != nil {
			return &fs.PathError{Op: "unzip", Path: entry.Name, Err: err}
		}
		size := entry.UncompressedSize64
		if maxBytes > 0 && (size > uint64(maxBytes) || declared > uint64(maxBytes)-size) {
			return tooLarge
		}
		declared += size
	}

	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	left := maxBytes
	for _, entry := range zr.File {
		n, err := extract(entry, dstDir, maxBytes > 0, left)
		if errors.Is(err, ErrFileTooLarge) {
			return tooLarge
		}
		if err != nil {
			return err
		}
		left -= n
	}
	return nil
}

// extract writes one entry below dstDir and returns the number of bytes written.
// The name of the entry must already have passed [SafeJoin]. An entry that is
// neither a regular file nor a directory is skipped. With limited set, a file of
// more than left bytes is discarded and [ErrFileTooLarge] is returned.
func extract(entry *zip.File, dstDir string, limited bool, left int64) (int64, error) {
	mode := entry.Mode()
	if !mode.IsDir() && !mode.IsRegular() {
		return 0, nil
	}
	name := filepath.Clean(filepath.FromSlash(entry.Name))
	if err := rejectLinks(dstDir, name); err != nil {
		return 0, err
	}
	path := filepath.Join(dstDir, name)
	if mode.IsDir() {
		return 0, os.MkdirAll(path, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return 0, err
	}
	rc, err := entry.Open()
	if err != nil {
		return 0, archiveError(err)
	}
	defer rc.Close()

	var written int64
	err = replaceFile(path, mode.Perm()&^0o022|0o400, func(out *os.File) error {
		// The declared size cannot be trusted, so the bytes are counted too.
		var r io.Reader = rc
		if limited && left < 1<<62 {
			r = io.LimitReader(rc, left+1)
		}
		written, err = io.Copy(out, r)
		if err != nil {
			return archiveError(err)
		}
		if limited && written > left {
			return ErrFileTooLarge
		}
		return nil
	})
	return written, err
}

// rejectLinks returns an error matching [ErrPathEscape] if an existing element
// of name, below dir, is a symbolic link. name must be a clean relative path.
// Checking stops at the first element that does not exist. dir itself is
// checked only if name is ".".
func rejectLinks(dir, name string) error {
	path := dir
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return &fs.PathError{Op: "resolve", Path: path, Err: ErrPathEscape}
		}
	}
	return nil
}

// gzipStream writes all of r to w in gzip format and finishes the stream. It does
// not close w or r.
func gzipStream(w io.Writer, r io.Reader) error {
	zw := gzip.NewWriter(w)
	if _, err := io.Copy(zw, r); err != nil {
		return err
	}
	return zw.Close()
}

// transformFile replaces dst, through [replaceFile], with what convert writes
// when reading src. dst gets the permission bits of src. It fails with an error
// matching fs.ErrInvalid if src is not a regular file or dst is the same file.
func transformFile(src, dst string, convert func(io.Writer, *os.File) error) error {
	info, err := statRegular(src)
	if err != nil {
		return err
	}
	if other, err := os.Stat(dst); err == nil && os.SameFile(info, other) {
		return &fs.PathError{Op: "compress", Path: dst, Err: fs.ErrInvalid}
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	return replaceFile(dst, info.Mode().Perm(), func(out *os.File) error { return convert(out, f) })
}

// replaceFile calls write on a temporary file next to path, then gives that file
// the mode perm, regardless of the umask, and renames it to path. On failure the
// temporary file is removed and path is left as it was. The file is not synced,
// so the replacement is not durable across a crash. Failure to set the mode is
// ignored on Windows and where it is not supported.
func replaceFile(path string, perm os.FileMode, write func(*os.File) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp_archive_*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close() // Already closed if the rename failed.
			os.Remove(tmp.Name())
		}
	}()
	if err = write(tmp); err != nil {
		return err
	}
	if err = tmp.Chmod(perm); err != nil && !errors.Is(err, errors.ErrUnsupported) && !IsWindows() {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return renameReplace(tmp.Name(), path)
}

// archiveError wraps a gzip, zip or flate format error, including an unexpected
// end of data, so that it matches [ErrCorruptArchive] as well as the original.
// Other errors, and nil, are returned unchanged. Use it only for errors from
// reading an archive: io.EOF counts as a format error.
func archiveError(err error) error {
	var corrupt flate.CorruptInputError
	for _, format := range []error{
		gzip.ErrHeader, gzip.ErrChecksum, zip.ErrFormat, zip.ErrAlgorithm, zip.ErrChecksum,
		io.ErrUnexpectedEOF, io.EOF,
	} {
		if errors.Is(err, format) {
			return fmt.Errorf("%w: %w", ErrCorruptArchive, err)
		}
	}
	if errors.As(err, &corrupt) {
		return fmt.Errorf("%w: %w", ErrCorruptArchive, err)
	}
	return err
}
