package replify

import (
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// GzipFile compresses the regular file src into dst in gzip format, as
// sysx.GzipFile does. dst is REPLACED only when compression succeeds, gets the
// permission bits of src and is not synced to disk.
//
// It fails with 400 if src is not a regular file or dst is src, with 404 if src
// or the parent directory of dst is missing, and with 409 on Linux and macOS if
// dst is a directory.
func (FileSystem) GzipFile(src, dst string) (bool, *wrapper) {
	return fsAckb("GzipFile", sysx.GzipFile(src, dst))
}

// GunzipFile decompresses the gzip file src into dst, as sysx.GunzipFile does.
// It replaces dst and fails as [FileSystem.GzipFile] does. Data that is not
// valid gzip, is truncated or fails its checksum also fails with 400 and matches
// [sysx.ErrCorruptArchive].
//
// The size of the result is not limited, so do not use GunzipFile on untrusted
// data without checking the free space.
func (FileSystem) GunzipFile(src, dst string) (bool, *wrapper) {
	return fsAckb("GunzipFile", sysx.GunzipFile(src, dst))
}

// ZipDir archives the tree below the directory src into the zip file dst, as
// sysx.ZipDir does. Symbolic links and other special files are SKIPPED, and the
// response is still successful. dst is REPLACED only on success and is not
// synced to disk.
//
// It fails with 400 if src is a link or not a directory, with 404 if src or the
// parent directory of dst is missing, and with 409 on Linux and macOS if dst is
// a directory.
func (FileSystem) ZipDir(src, dst string) (bool, *wrapper) {
	return fsAckb("ZipDir", sysx.ZipDir(src, dst))
}

// Unzip extracts the zip file src into the directory dstDir, creating it if
// needed and REPLACING files that exist, as sysx.Unzip does. maxBytes limits the
// total uncompressed size; 0 means no limit. The number of entries is not
// limited.
//
// It fails with:
//   - 400 if an entry has an unsafe name such as "../x", in which case nothing
//     is extracted; if the archive is broken; or if maxBytes is negative or
//     dstDir is empty.
//   - 403 if an entry goes through a symbolic link in dstDir. A "./" entry does
//     so if dstDir itself is a link.
//   - 404 if src is missing.
//   - 409 if a file in the archive would replace a directory, on Linux and
//     macOS.
//   - 413 if the content exceeds maxBytes; the response matches
//     [ErrFileTooLarge].
//
// Extraction is not atomic: after a failure, what was already extracted remains.
// Extracted files are not synced to disk. Do not extract into a directory that
// others can change during the call.
func (FileSystem) Unzip(src, dstDir string, maxBytes int64) (bool, *wrapper) {
	return fsAckb("Unzip", sysx.Unzip(src, dstDir, maxBytes))
}

// GzipResource compresses the regular file srcPath into a new [Resource] backed
// by a temporary file, with the content type [MimeGZIP], positioned at the start
// and ready to upload or serve. On success the caller must Close it, which
// deletes the temporary file.
//
// The name of the resource is srcPath+".gz", including any directory, so pass it
// through filepath.Base before showing it to a client.
//
// On failure the result is nil: 404 if srcPath is missing and 400 if it is not a
// regular file.
func (FileSystem) GzipResource(srcPath string) (*Resource, *wrapper) {
	v, err := sysx.GzipResource(srcPath)
	return v, fsAck("GzipResource", err)
}

// CleanupOldFiles DELETES the regular files below dir, at any depth, whose base
// name matches the wildcard pattern ("*" and "?") and that were modified more
// than maxAge ago, as sysx.CleanupOldFiles does. Directories and symbolic links
// are never removed or followed. A maxAge of 0 matches every file modified
// before now.
//
// It returns the number of files removed, also on failure: a failed removal
// stops the cleanup, and the files already removed stay removed. A negative
// maxAge, an empty dir or pattern, or a dir that is not a directory fails with
// 400, and a missing dir with 404; nothing is removed then.
func (FileSystem) CleanupOldFiles(dir, pattern string, maxAge time.Duration) (int, *wrapper) {
	v, err := sysx.CleanupOldFiles(dir, pattern, maxAge)
	return v, fsAck("CleanupOldFiles", err)
}
