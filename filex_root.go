package replify

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/polarixa/replify/pkg/sysx"
)

// maxRootLinks bounds the symbolic links followed to resolve one name.
const maxRootLinks = 40

// RootFS gives access to the files below one directory. Names are relative
// to it. Obtain one from [FileSystem.OpenRoot] and Close it. It is safe for
// concurrent use.
//
// A name that is empty, absolute, contains ".." or a NUL byte fails with 400.
// A symbolic link that leads outside the directory, including any link with
// an absolute target, fails with 403. Nothing outside is read or changed.
//
// Symbolic links are resolved before [os.Root] is used. A process that can
// replace directories with links below the root while a call runs is stopped
// only by os.Root, whose protection is incomplete in some Go 1.24 releases;
// see [sysx.OpenRoot].
type RootFS struct {
	root *os.Root
}

// SafeJoin is sysx.SafeJoin: it joins the untrusted name to base and fails
// with 400 if name is not a plain relative path. It does not resolve symbolic
// links; use [FileSystem.OpenRoot] to open files.
func (FileSystem) SafeJoin(base, name string) (string, *wrapper) {
	v, err := sysx.SafeJoin(base, name)
	return v, fsAck("SafeJoin", err)
}

// OpenRoot opens the directory base as a [RootFS]. On success the caller must
// Close it; on failure the result is nil.
func (FileSystem) OpenRoot(base string) (*RootFS, *wrapper) {
	// An absolute path keeps link lookups valid if the process changes directory.
	abs, err := filepath.Abs(base)
	if err != nil || base == "" {
		return nil, fsFail("OpenRoot", errors.Join(fs.ErrInvalid, err))
	}
	root, err := sysx.OpenRoot(abs)
	if err != nil {
		return nil, fsFail("OpenRoot", err)
	}
	return &RootFS{root: root}, fsOK()
}

// ReadFile returns the whole content of the file name.
func (r *RootFS) ReadFile(name string) ([]byte, *wrapper) {
	f, err := r.open(name)
	if err != nil {
		return nil, rootFail("ReadFile", err)
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, rootFail("ReadFile", err)
	}
	return data, fsOK()
}

// WriteFile creates or REPLACES the file name with data. A new file gets the
// permission bits of perm, before the umask, and an existing one keeps its
// own. Parent directories are not created. It is not atomic.
func (r *RootFS) WriteFile(name string, data []byte, perm os.FileMode) (bool, *wrapper) {
	path, err := r.resolve(name, true)
	if err != nil {
		return false, rootFail("WriteFile", err)
	}
	f, err := r.root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm.Perm())
	if err != nil {
		return false, rootFail("WriteFile", err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return false, rootFail("WriteFile", err)
	}
	return true, fsOK()
}

// ListDir returns the names of all entries of the directory name, sorted. Use
// "." for the root itself.
func (r *RootFS) ListDir(name string) ([]string, *wrapper) {
	f, err := r.open(name)
	if err != nil {
		return nil, rootFail("ListDir", err)
	}
	defer f.Close()

	names, err := f.Readdirnames(-1)
	if err != nil {
		return nil, rootFail("ListDir", err)
	}
	slices.Sort(names)
	return names, fsOK()
}

// Remove DELETES the file or empty directory name. A symbolic link is removed
// itself, not its target. The root itself cannot be removed.
func (r *RootFS) Remove(name string) (bool, *wrapper) {
	path, err := r.resolve(name, false)
	if err == nil && path == "." {
		err = sysx.ErrUnsafePath
	}
	if err == nil {
		err = r.root.Remove(path)
	}
	if err != nil {
		return false, rootFail("Remove", err)
	}
	return true, fsOK()
}

// FS returns the tree as a read-only [fs.FS], for example for
// http.FileServer(http.FS(r.FS())). A link that leads outside the root fails
// with an error matching fs.ErrPermission, which http.FileServer answers
// with 403.
func (r *RootFS) FS() fs.FS {
	return rootDirFS{r}
}

// Close releases the root. Calls made afterwards fail.
func (r *RootFS) Close() (bool, *wrapper) {
	if r == nil || r.root == nil {
		return fsAckb("Close", ErrNilResource)
	}
	return fsAckb("Close", r.root.Close())
}

// open opens name for reading after resolving it.
func (r *RootFS) open(name string) (*os.File, error) {
	path, err := r.resolve(name, true)
	if err != nil {
		return nil, err
	}
	return r.root.Open(path)
}

// resolve validates name and returns the equivalent path below the root that
// has no ".." element and no symbolic link, so that os.Root never has to
// follow either. The last element is resolved only if followLast is true.
//
// Elements that do not exist are kept as they are.
func (r *RootFS) resolve(name string, followLast bool) (string, error) {
	if r == nil || r.root == nil {
		return "", ErrNilResource
	}
	if _, err := sysx.SafeJoin(".", name); err != nil {
		return "", err
	}

	done := "."
	rest := strings.Split(filepath.ToSlash(filepath.Clean(name)), "/")
	links := 0
	for len(rest) > 0 {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..": // Only a link target can contain it.
			if done == "." {
				return "", sysx.ErrPathEscape
			}
			done = filepath.Dir(done)
			continue
		}

		next := filepath.Join(done, part)
		info, err := r.root.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) && !slices.Contains(rest, "..") {
			return filepath.Join(append([]string{next}, rest...)...), nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 || (!followLast && len(rest) == 0) {
			done = next
			continue
		}

		if links++; links > maxRootLinks {
			return "", &fs.PathError{Op: "open", Path: name, Err: syscall.ELOOP}
		}
		target, err := os.Readlink(filepath.Join(r.root.Name(), next))
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) || filepath.VolumeName(target) != "" ||
			strings.HasPrefix(filepath.ToSlash(target), "/") {
			return "", sysx.ErrPathEscape
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	return done, nil
}

// rootFail is [fsFail] for an operation on a [RootFS]. It reports the escape
// error of os.Root, which is not exported, as [sysx.ErrPathEscape].
func rootFail(op string, err error) *wrapper {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Err.Error() == "path escapes from parent" {
		err = errors.Join(sysx.ErrPathEscape, err)
	}
	return fsFail(op, err)
}

// rootDirFS is the [fs.FS] of a [RootFS].
type rootDirFS struct{ r *RootFS }

// Open implements [fs.FS].
func (d rootDirFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	path := "."
	if name != "." {
		var err error
		if path, err = d.r.resolve(filepath.FromSlash(name), true); err != nil {
			return nil, &fs.PathError{Op: "open", Path: name, Err: err}
		}
	} else if d.r == nil || d.r.root == nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: ErrNilResource}
	}
	return d.r.root.FS().Open(filepath.ToSlash(path))
}
