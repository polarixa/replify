package replify

import (
	"os"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

// Chmod changes the mode of path, following symbolic links. On Windows only
// the owner's write bit has an effect.
func (FileSystem) Chmod(path string, mode os.FileMode) (bool, *wrapper) {
	return fsAckb("Chmod", sysx.Chmod(path, mode))
}

// Chtimes sets the access and modification times of path, following symbolic
// links. A zero time.Time leaves that time unchanged.
func (FileSystem) Chtimes(path string, atime, mtime time.Time) (bool, *wrapper) {
	return fsAckb("Chtimes", sysx.Chtimes(path, atime, mtime))
}

// Chown changes the numeric owner and group of path, following symbolic
// links; -1 leaves an id unchanged. On Windows it always fails with 501 and
// matches [sysx.ErrChownUnsupported].
func (FileSystem) Chown(path string, uid, gid int) (bool, *wrapper) {
	return fsAckb("Chown", sysx.Chown(path, uid, gid))
}

// CreateSymlink creates link pointing to target, as sysx.CreateSymlink does.
// An existing link fails with 409.
func (FileSystem) CreateSymlink(target, link string) (bool, *wrapper) {
	return fsAckb("CreateSymlink", sysx.CreateSymlink(target, link))
}

// ReadLink returns the target stored in the symbolic link at path. A path
// that is not a link fails with 400. It returns "" on failure.
func (FileSystem) ReadLink(path string) (string, *wrapper) {
	v, err := sysx.ReadLink(path)
	return v, fsAck("ReadLink", err)
}

// EvalSymlinks returns path with all symbolic links resolved. A dangling link
// fails with 404. It does not confine path; see [FileSystem.OpenRoot]. It
// returns "" on failure.
func (FileSystem) EvalSymlinks(path string) (string, *wrapper) {
	v, err := sysx.EvalSymlinks(path)
	return v, fsAck("EvalSymlinks", err)
}

// FilesEqual reports whether two regular files have the same content, as
// sysx.FilesEqual does.
//
// Unlike the predicates of [FileSystem], a false answer is not a failure:
// files that differ give false with a successful response. The response fails
// only if the files cannot be compared, for example 404 if one is missing or
// 400 if one is not a regular file. Test w.IsError() before using the answer.
func (FileSystem) FilesEqual(a, b string) (bool, *wrapper) {
	v, err := sysx.FilesEqual(a, b)
	return v, fsAck("FilesEqual", err)
}

// UniqueName returns path, or if it is taken the first free "name (n).ext",
// as sysx.UniqueName does. It reserves nothing. It fails with 409 if all 1000
// candidates are taken, and returns "" on failure.
func (FileSystem) UniqueName(path string) (string, *wrapper) {
	v, err := sysx.UniqueName(path)
	return v, fsAck("UniqueName", err)
}
