package sysx

import (
	"errors"
	"io/fs"
	"os"
)

// stagingPattern names the directories made by [WithStaging].
const stagingPattern = ".staging-*"

// SwapSymlink makes the symbolic link at link point to newTarget, creating the
// link if nothing is there. It is meant for switching a "current" link between
// release directories.
//
// On Unix the switch is ATOMIC: a new link is made next to link and renamed
// over it, so a reader sees either the old target or the new one. A crash can
// leave the temporary link (".swap-*") behind. The change is not synced to
// disk.
//
// On Windows the switch is NOT atomic: the old link is removed and a new one is
// created, so readers can find no link in between, and a crash at that moment
// leaves none. If creating fails, restoring the old link is attempted. Windows
// also decides when creating a link whether it is a file or a directory link,
// so create the target first; and it may require Developer Mode or
// administrator rights.
//
// newTarget is stored as given and is NOT checked: it may not exist. A relative
// newTarget is relative to the directory of link, not to the working directory.
//
// Parameters:
//   - `link`: the link to create or retarget. Its directory must exist.
//   - `newTarget`: what the link points to afterwards.
//
// Returns:
//
// nil on success. An empty argument fails with an error matching fs.ErrInvalid.
// If something other than a symbolic link is at link, it is left untouched and
// the error matches fs.ErrExist.
func SwapSymlink(link, newTarget string) error {
	if link == "" || newTarget == "" {
		return &os.LinkError{Op: "swapsymlink", Old: newTarget, New: link, Err: fs.ErrInvalid}
	}
	info, err := os.Lstat(link)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return swapLink(link, newTarget)
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink == 0:
		return &os.LinkError{Op: "swapsymlink", Old: newTarget, New: link, Err: fs.ErrExist}
	}
	return swapLink(link, newTarget)
}

// WithStaging creates an empty directory ".staging-<random>" in parent, calls
// fn with its path and removes it afterwards, also when fn fails or panics.
// Because it is inside parent, it is on the same file system as its siblings
// there (unless something is mounted on it), so fn can publish a finished
// release with a rename, for example to parent/v2, followed by [SwapSymlink].
// What fn has moved out is kept.
//
// The directory has mode 0700, before the umask. Change it before renaming the
// staging directory itself into a place that others read.
//
// A process that is killed leaves the directory behind, and so does a removal
// that fails, for example because fn made a subdirectory read-only.
//
// Parameters:
//   - `parent`: an existing directory; it must not be empty.
//   - `fn`: what to do with the staging directory. It must not be nil.
//
// Returns:
//
// The error of fn, joined with the error of the removal if that fails too. A
// panic of fn is not recovered. An empty parent or a nil fn matches
// fs.ErrInvalid, and a missing parent fs.ErrNotExist.
func WithStaging(parent string, fn func(staging string) error) (err error) {
	// os.MkdirTemp would take an empty parent to mean the system temporary
	// directory, which can be on another file system.
	if parent == "" || fn == nil {
		return &fs.PathError{Op: "staging", Path: parent, Err: fs.ErrInvalid}
	}
	staging, err := os.MkdirTemp(parent, stagingPattern)
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.RemoveAll(staging); removeErr != nil {
			err = errors.Join(err, removeErr)
		}
	}()
	return fn(staging)
}
