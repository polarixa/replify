package sysx_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/polarixa/replify/pkg/sysx"
)

func seed(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func contentOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != want {
		t.Errorf("mode of %s = %o, want %o", filepath.Base(path), got, want)
	}
}

func needModeBits(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mode bits do not restrict this user")
	}
}

func needSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestSafety_CopyFileOntoItself(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "a")
	seed(t, src, "precious", 0o600)
	if err := sysx.CopyFile(src, src); err == nil {
		t.Error("CopyFile(a, a) = nil, want error")
	}
	link := filepath.Join(d, "l")
	needSymlink(t, src, link)
	if err := sysx.CopyFile(src, link); err == nil {
		t.Error("CopyFile(a, link to a) = nil, want error")
	}
	if got := contentOf(t, src); got != "precious" {
		t.Errorf("source content = %q", got)
	}
}

func TestSafety_CopyFileMode(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "a"), filepath.Join(d, "b")
	seed(t, src, "secret", 0o600)
	if err := sysx.CopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	wantMode(t, dst, 0o600)
}

func TestSafety_AdoptedFileSurvivesClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "user.db")
	seed(t, path, "data", 0o600)
	for _, autoClose := range []bool{false, true} {
		res, err := sysx.NewResource().FromPath(path, autoClose)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Close()
		if !sysx.FileExists(path) {
			t.Fatalf("FromPath(autoClose=%v): Close deleted the adopted file", autoClose)
		}
	}
	res, err := sysx.NewResource().WithRemoveOnClose(true).FromPath(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Close(); err != nil {
		t.Fatal(err)
	}
	if sysx.FileExists(path) {
		t.Error("explicit WithRemoveOnClose(true) did not remove the file")
	}
}

func TestSafety_DestinationInsideSource(t *testing.T) {
	ops := map[string]func(src, dst string) error{"Move": sysx.Move, "CopyDir": sysx.CopyDir}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			d := t.TempDir()
			src := filepath.Join(d, "src")
			seed(t, filepath.Join(src, "f"), "x", 0o644)
			for _, dst := range []string{src, filepath.Join(src, "sub"), filepath.Join(src, "a", "b")} {
				if name == "Move" && dst == src {
					continue // renaming a path onto itself is a no-op
				}
				if err := op(src, dst); err == nil {
					t.Errorf("%s(src, %s) = nil, want error", name, dst)
				}
			}
			if entries, _ := os.ReadDir(src); len(entries) != 1 {
				t.Errorf("source has %d entries, want 1", len(entries))
			}
		})
	}
}

func TestSafety_MoveDoesNotMergeOrDuplicate(t *testing.T) {
	d := t.TempDir()
	seed(t, filepath.Join(d, "src", "f"), "new", 0o644)
	seed(t, filepath.Join(d, "dst", "f"), "old", 0o644)
	if err := sysx.Move(filepath.Join(d, "src"), filepath.Join(d, "dst")); err == nil {
		t.Error("Move onto a non-empty directory = nil, want error")
	}
	if got := contentOf(t, filepath.Join(d, "dst", "f")); got != "old" {
		t.Errorf("destination content = %q, want untouched", got)
	}

	needModeBits(t)
	ro := filepath.Join(d, "ro")
	seed(t, filepath.Join(ro, "f"), "x", 0o644)
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(ro, 0o755)
	err := sysx.Move(filepath.Join(ro, "f"), filepath.Join(d, "copy"))
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Move from read-only directory = %v, want permission error", err)
	}
	if sysx.FileExists(filepath.Join(d, "copy")) {
		t.Error("Move left a duplicate behind")
	}
}

func TestSafety_RemoveIfExistReportsErrors(t *testing.T) {
	d := t.TempDir()
	link := filepath.Join(d, "dangling")
	needSymlink(t, filepath.Join(d, "nowhere"), link)
	for _, remove := range []func(string) error{sysx.RemoveFileIfExist, sysx.RemoveDirIfExist} {
		_ = os.Symlink(filepath.Join(d, "nowhere"), link)
		if err := remove(link); err != nil {
			t.Fatal(err)
		}
		if sysx.IsSymlink(link) {
			t.Error("dangling link was left in place")
		}
		if err := remove(filepath.Join(d, "missing")); err != nil {
			t.Errorf("missing path: %v", err)
		}
	}

	needModeBits(t)
	p := filepath.Join(d, "p")
	seed(t, filepath.Join(p, "f"), "x", 0o644)
	seed(t, filepath.Join(p, "sub", "f"), "x", 0o644)
	if err := os.Chmod(p, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o755)
	if err := sysx.RemoveFileIfExist(filepath.Join(p, "f")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("RemoveFileIfExist = %v, want permission error", err)
	}
	if err := sysx.RemoveDirIfExist(filepath.Join(p, "sub")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("RemoveDirIfExist = %v, want permission error", err)
	}
}

func TestSafety_AtomicOpenFileTruncatesAfterLock(t *testing.T) {
	for _, flags := range []sysx.FileOpenFlags{sysx.CRWT, sysx.TARW} {
		path := filepath.Join(t.TempDir(), "c")
		held, err := sysx.AtomicOpenFile(path, sysx.CRW, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := held.WriteString("held data"); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			f, err := sysx.AtomicOpenFile(path, flags, 0o600)
			if err == nil {
				err = f.Close()
			}
			done <- err
		}()
		time.Sleep(100 * time.Millisecond)
		buf := make([]byte, 64)
		n, _ := held.ReadAt(buf, 0)
		if string(buf[:n]) != "held data" {
			t.Errorf("%v truncated while another handle held the lock: %q", flags, buf[:n])
		}
		if err := held.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := contentOf(t, path); got != "" {
			t.Errorf("%v did not truncate after taking the lock: %q", flags, got)
		}
	}
}

func TestSafety_AtomicWriteMode(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "s")
	seed(t, path, "x", 0o600)
	if err := sysx.AtomicWriteBytes(path, []byte("y")); err != nil {
		t.Fatal(err)
	}
	wantMode(t, path, 0o600)
	if err := sysx.NewSafeFileWriter(path).Overwrite([]byte("z")); err != nil {
		t.Fatal(err)
	}
	wantMode(t, path, 0o600)
	fresh := filepath.Join(d, "fresh")
	if err := sysx.NewSafeFileWriter(fresh).WithPerm(0o600).Overwrite([]byte("z")); err != nil {
		t.Fatal(err)
	}
	wantMode(t, fresh, 0o600)
	other := filepath.Join(d, "other")
	if err := sysx.AtomicWriteBytes(other, []byte("z")); err != nil {
		t.Fatal(err)
	}
	wantMode(t, other, 0o644)
}

func TestSafety_CopyDirLinks(t *testing.T) {
	d := t.TempDir()
	seed(t, filepath.Join(d, "secret"), "top", 0o600)

	t.Run("escaping source link", func(t *testing.T) {
		for name, target := range map[string]string{"rel": filepath.Join("..", "secret"), "abs": filepath.Join(d, "secret")} {
			src := filepath.Join(d, name)
			if err := os.MkdirAll(src, 0o755); err != nil {
				t.Fatal(err)
			}
			needSymlink(t, target, filepath.Join(src, "l"))
			dst := filepath.Join(d, name+"-out")
			if err := sysx.CopyDir(src, dst); !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("%s: CopyDir = %v, want invalid", name, err)
			}
			if sysx.IsSymlink(filepath.Join(dst, "l")) {
				t.Errorf("%s: escaping link was recreated", name)
			}
		}
	})

	t.Run("internal link is kept and rerun succeeds", func(t *testing.T) {
		src, dst := filepath.Join(d, "in"), filepath.Join(d, "in-out")
		seed(t, filepath.Join(src, "f"), "x", 0o644)
		needSymlink(t, "f", filepath.Join(src, "l"))
		for range 2 {
			if err := sysx.CopyDir(src, dst); err != nil {
				t.Fatal(err)
			}
		}
		if target, err := os.Readlink(filepath.Join(dst, "l")); err != nil || target != "f" {
			t.Errorf("link = %q, %v", target, err)
		}
	})

	t.Run("link already in destination is not followed", func(t *testing.T) {
		victim := filepath.Join(d, "victim")
		seed(t, victim, "v", 0o644)
		src, dst := filepath.Join(d, "s2"), filepath.Join(d, "d2")
		seed(t, filepath.Join(src, "f"), "attack", 0o644)
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		needSymlink(t, victim, filepath.Join(dst, "f"))
		if err := sysx.CopyDir(src, dst); !errors.Is(err, fs.ErrExist) {
			t.Errorf("CopyDir = %v, want exist", err)
		}
		if got := contentOf(t, victim); got != "v" {
			t.Errorf("victim = %q", got)
		}
	})
}

func TestSafety_TailMatchesReadLines(t *testing.T) {
	for _, content := range []string{"a\n\n\n", "\n", "a\r\nb\r\n", "a\nb", "a\nb\n"} {
		path := filepath.Join(t.TempDir(), "t")
		seed(t, path, content, 0o644)
		want, err := sysx.ReadLines(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := sysx.Tail(path, 10)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("content %q: Tail = %q, ReadLines = %q", content, got, want)
		}
	}
}

func TestSafety_CrossSpellingLocks(t *testing.T) {
	t.Chdir(t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	a := sysx.FileMutexForTest("f")
	for _, other := range []string{"./f", filepath.Join(wd, "f")} {
		if sysx.FileMutexForTest(other) != a {
			t.Errorf("%q and %q use different locks", "f", other)
		}
	}
}

func TestSafety_MoveAcrossDevices(t *testing.T) {
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	seed(t, src, "new", 0o600)
	seed(t, dst, "old", 0o644)
	if err := sysx.MoveAcrossDevicesForTest(src, dst); err != nil {
		t.Fatal(err)
	}
	wantMode(t, dst, 0o600)
	if got := contentOf(t, dst); got != "new" || sysx.FileExists(src) {
		t.Errorf("dst = %q, source exists = %v", got, sysx.FileExists(src))
	}

	tree, out := filepath.Join(d, "tree"), filepath.Join(d, "out")
	seed(t, filepath.Join(tree, "f"), "x", 0o644)
	needSymlink(t, dst, filepath.Join(tree, "external"))
	seed(t, filepath.Join(out, "keep"), "k", 0o644)
	if err := sysx.MoveAcrossDevicesForTest(tree, out); err == nil {
		t.Error("move onto a non-empty directory = nil, want error")
	}
	if err := os.Remove(filepath.Join(out, "keep")); err != nil {
		t.Fatal(err)
	}
	if err := sysx.MoveAcrossDevicesForTest(tree, out); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(out, "external")); err != nil || target != dst {
		t.Errorf("external link = %q, %v", target, err)
	}
	if sysx.DirExists(tree) {
		t.Error("source directory still exists")
	}
}
