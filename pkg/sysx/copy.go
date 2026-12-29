package sysx

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// copyFile streams src into dst. extraFlags are added to the flags used to
// open dst.
func copyFile(src, dst string, extraFlags int) error {
	return copyFileWith(src, dst, extraFlags, io.Copy)
}

// transferFunc copies the content of in to out, like io.Copy.
type transferFunc func(out io.Writer, in io.Reader) (int64, error)

// copyFileWith is copyFile with the content moved by transfer.
func copyFileWith(src, dst string, extraFlags int, transfer transferFunc) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return &os.PathError{Op: "copy", Path: src, Err: syscall.EISDIR}
	}
	// No O_TRUNC: dst may be the source itself, which is only known once open.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|extraFlags, info.Mode().Perm())
	if err != nil {
		return err
	}
	err = overwrite(out, in, info, transfer)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// overwrite replaces the content of out with that of in, refusing to do so
// when both are the same file.
func overwrite(out, in *os.File, inInfo os.FileInfo, transfer transferFunc) error {
	outInfo, err := out.Stat()
	if err != nil {
		return err
	}
	if os.SameFile(inInfo, outInfo) {
		return &os.PathError{Op: "copy onto itself", Path: out.Name(), Err: fs.ErrInvalid}
	}
	if outInfo.Mode().IsRegular() {
		if err := out.Truncate(0); err != nil {
			return err
		}
	}
	_, err = transfer(out, in)
	return err
}

// isWithin reports whether path is the directory root or lies inside it. The
// longest existing part of path is resolved first, and directories are compared
// by identity, so links and case-insensitive names cannot hide the relation.
func isWithin(root, path string) bool {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return false
	}
	current, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			current = resolved
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	for {
		if info, err := os.Stat(current); err == nil && os.SameFile(info, rootInfo) {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}

// linkEscapes reports whether the link at linkPath, which lies under root,
// points outside root.
func linkEscapes(root, linkPath, target string) bool {
	if filepath.IsAbs(target) {
		return !isWithin(root, target)
	}
	// Lexically, the link must not climb above root, or its copy would point
	// outside the destination tree.
	dir, err := filepath.Rel(root, filepath.Dir(linkPath))
	if err != nil {
		return true
	}
	joined := filepath.Join(dir, target)
	if joined == ".." || strings.HasPrefix(joined, ".."+string(filepath.Separator)) {
		return true
	}
	// Physically, a chain of links must not lead outside either.
	return !isWithin(root, linkPath)
}

// copyDir implements CopyDir. With keepLinks, links are recreated verbatim even
// when they point outside src, as a rename would keep them.
func copyDir(ctx context.Context, src, dst string, keepLinks bool) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &os.PathError{Op: "CopyDir", Path: src, Err: os.ErrInvalid}
	}
	if isWithin(src, dst) {
		return &os.LinkError{Op: "CopyDir into itself", Old: src, New: dst, Err: os.ErrInvalid}
	}
	return copyTree(ctx, src, src, dst, info.Mode(), keepLinks)
}

// copyTree copies the directory src, which lies under root, to dst.
func copyTree(ctx context.Context, root, src, dst string, mode os.FileMode, keepLinks bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, mode); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		from := filepath.Join(src, entry.Name())
		to := filepath.Join(dst, entry.Name())
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := copyEntry(ctx, root, from, to, entry, keepLinks); err != nil {
			return err
		}
	}
	return nil
}

// copyEntry copies one directory entry without following a link that already
// exists at the destination.
func copyEntry(ctx context.Context, root, from, to string, entry os.DirEntry, keepLinks bool) error {
	var link string
	isLink := entry.Type()&os.ModeSymlink != 0
	if isLink {
		var err error
		if link, err = os.Readlink(from); err != nil {
			return err
		}
		if !keepLinks && linkEscapes(root, from, link) {
			return fmt.Errorf("sysx: CopyDir: symlink %q target %q escapes source directory %q: %w",
				from, link, root, os.ErrInvalid)
		}
	}
	if existing, err := os.Lstat(to); err == nil && existing.Mode()&os.ModeSymlink != 0 {
		if current, err := os.Readlink(to); isLink && err == nil && current == link {
			return nil // already copied
		}
		return &os.PathError{Op: "CopyDir over link", Path: to, Err: os.ErrExist}
	}

	switch {
	case entry.IsDir():
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyTree(ctx, root, from, to, info.Mode(), keepLinks)
	case isLink:
		if os.Symlink(link, to) == nil {
			return nil
		}
		// On Windows, creating a link needs elevated privileges or Developer
		// Mode. Fall back to copying the target as a regular file.
		target := link
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(from), link)
		}
		return copyFileWith(target, to, openNoFollow, contextCopy(ctx))
	default:
		return copyFileWith(from, to, openNoFollow, contextCopy(ctx))
	}
}

// moveAcrossDevices completes a Move that rename cannot do, keeping the rules
// of rename: a file or link replaces a destination file, and a directory only
// replaces a missing or empty one.
func moveAcrossDevices(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	dstInfo, err := os.Lstat(dst)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	fail := func(cause error) error {
		return &os.LinkError{Op: "rename", Old: src, New: dst, Err: cause}
	}

	switch {
	case info.IsDir():
		if exists && !dstInfo.IsDir() {
			return fail(syscall.ENOTDIR)
		}
		if exists {
			empty, err := IsDirEmpty(dst)
			if err != nil {
				return err
			}
			if !empty {
				return fail(syscall.ENOTEMPTY)
			}
		}
		if err := copyDir(context.Background(), src, dst, true); err != nil {
			return err
		}
		return os.RemoveAll(src)
	case exists && dstInfo.IsDir():
		return fail(syscall.EISDIR)
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := RemoveFileIfExist(dst); err != nil {
			return err
		}
		if err := os.Symlink(link, dst); err != nil {
			return err
		}
	default:
		// Copy next to dst and rename, so a link at dst is replaced, not
		// followed, and a failed copy leaves dst as it was.
		tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp_move_*")
		if err != nil {
			return err
		}
		tmpPath := tmp.Name()
		defer os.Remove(tmpPath)
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := copyFile(src, tmpPath, 0); err != nil {
			return err
		}
		if err := os.Chmod(tmpPath, info.Mode().Perm()); err != nil {
			return err
		}
		if err := renameReplace(tmpPath, dst); err != nil {
			return err
		}
	}
	return os.Remove(src)
}
