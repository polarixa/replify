package replify

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func wantFSOK(t *testing.T, r *wrapper) {
	t.Helper()
	if r == nil {
		t.Fatal("R is nil")
	}
	if r.IsError() || r.StatusCode() != http.StatusOK || r.IsReasonPresent() {
		t.Fatalf("response = %s (%v), want success", r.JSON(), r.Cause())
	}
}

func wantFSFailure(t *testing.T, r *wrapper, status int, code ReasonCode, category ReasonCategory) {
	t.Helper()
	if r == nil {
		t.Fatal("R is nil")
	}
	if !r.IsError() || r.StatusCode() != status || r.reason.code != code || r.reason.category != category {
		t.Fatalf("response = %s (%v), want %d %s %s", r.JSON(), r.Cause(), status, code, category)
	}
}

type errorCase struct {
	err      error
	status   int
	code     ReasonCode
	category ReasonCategory
}

func TestFS_Classifier(t *testing.T) {
	type want struct {
		status   int
		code     ReasonCode
		category ReasonCategory
	}
	denied := want{403, ReasonCodePermissionDenied, CategoryAuthorization}
	invalid := want{400, ReasonCodeInvalidRequest, CategoryValidation}
	tests := map[string]struct {
		err  error
		want want
	}{
		"permission":   {fs.ErrPermission, denied},
		"not exist":    {fs.ErrNotExist, want{404, ReasonCodeFileNotFound, CategoryResourceLifecycle}},
		"exist":        {fs.ErrExist, want{409, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle}},
		"invalid":      {fs.ErrInvalid, invalid},
		"nil resource": {ErrNilResource, invalid},
		"closed":       {fs.ErrClosed, want{500, ReasonCodeInternalError, CategorySystem}},
		"unknown":      {errors.New("boom"), want{500, ReasonCodeInternalError, CategorySystem}},
	}
	// Error codes of the platform the test runs on.
	for name, c := range platformErrorCases() {
		tests[name] = struct {
			err  error
			want want
		}{c.err, want{c.status, c.code, c.category}}
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// As returned by the os package, then wrapped again.
			err := fmt.Errorf("context: %w", &fs.PathError{Op: "op", Path: "/secret/path", Err: tt.err})
			r := fsFail("Test", err)
			wantFSFailure(t, r, tt.want.status, tt.want.code, tt.want.category)
			if !errors.Is(r, tt.err) {
				t.Errorf("errors.Is(r, %v) = false", tt.err)
			}
			var pathErr *fs.PathError
			if !errors.As(r, &pathErr) || pathErr.Path != "/secret/path" {
				t.Errorf("errors.As = %v", pathErr)
			}
		})
	}
}

func TestFS_ErrorsAreInspectableButNotSerialized(t *testing.T) {
	secret := t.TempDir()
	missing := filepath.Join(secret, "missing")
	_, r := FS.ReadString(missing)
	wantFSFailure(t, r, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	var pathErr *fs.PathError
	if !errors.Is(r, fs.ErrNotExist) || !errors.As(r, &pathErr) || pathErr.Path != missing {
		t.Fatalf("errors.Is/As failed: %v", r.Cause())
	}
	if r.Message() != "ReadString: file not found" || r.StackTrace() == nil {
		t.Errorf("message = %q, stack = %v", r.Message(), r.StackTrace() != nil)
	}

	// Errors whose text holds a path, including from caller code.
	leaky := errors.New("cannot read " + secret)
	_, file := FS.WriteString(filepath.Join(secret, "f"), "line\n")
	wantFSOK(t, file)
	_, handler := FS.StreamLines(filepath.Join(secret, "f"), func(string) error { return leaky })
	_, reader := FS.AppendOrCopyFrom(filepath.Join(secret, "g"), failingReader{leaky}, nil)
	_, self := FS.CopyFile(filepath.Join(secret, "f"), filepath.Join(secret, "f"))
	for _, resp := range []*wrapper{r, handler, reader, self} {
		for _, out := range []string{resp.JSON(), resp.JSONPretty()} {
			if strings.Contains(out, secret) || strings.Contains(out, filepath.Base(secret)) {
				t.Errorf("serialized response exposes a path: %s", out)
			}
		}
	}
	if !errors.Is(handler, leaky) || !errors.Is(reader, leaky) {
		t.Error("caller errors are not reachable")
	}
}

type failingReader struct{ err error }

func (f failingReader) Read([]byte) (int, error) { return 0, f.err }

func TestFS_Operations(t *testing.T) {
	d := t.TempDir()
	p := func(name ...string) string { return filepath.Join(append([]string{d}, name...)...) }
	for _, r := range []*wrapper{
		second(FS.WriteString(p("a"), "one\ntwo\n")),
		second(FS.AppendString(p("a"), "three\n")),
		second(FS.AtomicWriteBytes(p("sub", "b"), []byte("b"))),
		second(FS.WriteBytes(p("c"), []byte("c"))),
		second(FS.WriteBytesWithLocked(p("c"), []byte("c"))),
		second(FS.WriteLines(p("lines"), []string{"x"})),
		second(FS.AppendBytes(p("c"), []byte("c"))),
		second(FS.AppendOrWriteBytes(p("j"), []byte("1"), []byte(","))),
		second(FS.CreateDir(p("e1", "e2"))),
		second(FS.CreateDirs(0o700, p("e3"))),
		second(FS.CreateSubDirs(0o700, p("e4"), "s")),
		second(FS.CopyFile(p("a"), p("a2"))),
		second(FS.CopyDir(p("sub"), p("sub2"))),
		second(FS.Move(p("a2"), p("a3"))),
		second(FS.Touch(p("t"))),
		second(FS.TruncateFile(p("t"), 4)),
		second(FS.RemoveFileIfExist(p("a3"))),
		second(FS.ClearDir(p("sub2"))),
		second(FS.RemoveDirIfExist(p("sub2"))),
		second(FS.RemoveDir(p("e4"))),
	} {
		wantFSOK(t, r)
	}

	lines, r := FS.ReadLines(p("a"))
	wantFSOK(t, r)
	if !reflect.DeepEqual(lines, []string{"one", "two", "three"}) {
		t.Errorf("ReadLines = %q", lines)
	}
	if n, r := FS.CountLines(p("a")); n != 3 || r.IsError() {
		t.Errorf("CountLines = %d", n)
	}
	if got, r := FS.Tail(p("a"), 1); r.IsError() || got[0] != "three" {
		t.Errorf("Tail = %q", got)
	}
	if got, r := FS.Head(p("a"), 1); r.IsError() || got[0] != "one" {
		t.Errorf("Head = %q", got)
	}
	if ok, r := FS.FileExists(p("a")); !ok || r.IsError() {
		t.Error("FileExists(existing) must be true with a successful response")
	}
	if size, r := FS.FileSize(p("t")); size != 4 || r.IsError() {
		t.Errorf("FileSize = %d", size)
	}
	if sum, r := FS.FileSHA256(p("c")); len(sum) != 64 || r.IsError() {
		t.Errorf("FileSHA256 = %q", sum)
	}
	if split, r := FS.SplitPath(p("a")); split.File != "a" || r.IsError() {
		t.Errorf("SplitPath = %+v", split)
	}
	if names, r := FS.ListDirDirs(d); len(names) == 0 || r.IsError() {
		t.Errorf("ListDirDirs = %q", names)
	}

	f, r := FS.OpenFile(p("a"), RO, 0)
	wantFSOK(t, r)
	f.Close()
	f, r = FS.AtomicOpenFile(p("a"), CWA, 0o600)
	wantFSOK(t, r)
	f.Close()
}

// ReplyPtr keeps the outcome of a response.
func TestFS_ReplyPtr(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "f")
	_, ok := FS.AtomicWriteBytes(path, []byte("x"))
	r := ok.ReplyPtr()
	wantFSOK(t, r.wrapper)
	if r.wrapper != ok || errors.Unwrap(r) != nil {
		t.Error("ReplyPtr changed the successful response")
	}

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mode bits do not restrict this user")
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	_, denied := FS.ReadBytes(path)
	before := denied.JSON()
	r = denied.ReplyPtr()
	wantFSFailure(t, r.wrapper, http.StatusForbidden, ReasonCodePermissionDenied, CategoryAuthorization)
	var pathErr *fs.PathError
	if !errors.Is(r, fs.ErrPermission) || !errors.As(r, &pathErr) || pathErr.Path != path {
		t.Errorf("error chain lost: %v", r.Cause())
	}
	if r.JSON() != before || strings.Contains(before, d) {
		t.Errorf("serialized response changed or exposes the path: %s", r.JSON())
	}
}

func TestFS_FalseAnswersAreFailures(t *testing.T) {
	d := t.TempDir()
	file, missing := filepath.Join(d, "f"), filepath.Join(d, "missing")
	wantFSOK(t, second(FS.WriteString(file, "text")))

	notFound := func(t *testing.T, r *wrapper) {
		t.Helper()
		wantFSFailure(t, r, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	}
	invalid := func(t *testing.T, r *wrapper) {
		t.Helper()
		wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
	}
	notEmpty := func(t *testing.T, r *wrapper) {
		t.Helper()
		wantFSFailure(t, r, 409, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency)
	}
	for name, check := range map[string]func(string) (bool, *wrapper){
		"FileExists": FS.FileExists, "DirExists": FS.DirExists, "IsFile": FS.IsFile, "IsDir": FS.IsDir,
		"IsSymlink": FS.IsSymlink, "IsExecutable": FS.IsExecutable, "IsReadable": FS.IsReadable,
		"IsWritable": FS.IsWritable, "IsBinary": FS.IsBinary, "IsDirEmpty": FS.IsDirEmpty,
		"IsSafeDirEmpty": FS.IsSafeDirEmpty,
	} {
		t.Run(name+"/missing", func(t *testing.T) {
			ok, r := check(missing)
			if ok {
				t.Fatal("answer = true")
			}
			notFound(t, r)
			if !errors.Is(r, fs.ErrNotExist) || strings.Contains(r.JSON(), filepath.Base(d)) {
				t.Errorf("error chain or redaction: %s", r.JSON())
			}
		})
	}

	for name, check := range map[string]func() (bool, *wrapper){
		"DirExists(file)": func() (bool, *wrapper) { return FS.DirExists(file) },
		"IsDir(file)":     func() (bool, *wrapper) { return FS.IsDir(file) },
		"IsFile(dir)":     func() (bool, *wrapper) { return FS.IsFile(d) },
		"IsSymlink(file)": func() (bool, *wrapper) { return FS.IsSymlink(file) },
		"IsBinary(text)":  func() (bool, *wrapper) { return FS.IsBinary(file) },
		"IsAbsPath(rel)":  func() (bool, *wrapper) { return FS.IsAbsPath("rel") },
	} {
		t.Run(name, func(t *testing.T) {
			ok, r := check()
			if ok {
				t.Fatal("answer = true")
			}
			invalid(t, r)
		})
	}
	_, r := FS.IsDirEmpty(d)
	notEmpty(t, r)
	_, r = FS.IsSafeDirEmpty(d)
	notEmpty(t, r)

	for _, r := range []*wrapper{
		second(FS.Ext("noext")),
		second(FS.Extname("noext")),
		second(FS.JoinPath()),
		second(FS.PathNoExt("")),
		second(FS.NameNoExt("")),
		second(FS.SplitPath("")),
		second(FS.HumanizeBytes(-1)),
	} {
		invalid(t, r)
	}
	wantFSOK(t, second(FS.IsFile(file)))
	wantFSOK(t, second(FS.IsDir(d)))
	wantFSOK(t, second(FS.IsWritable(file)))
	wantFSOK(t, second(FS.IsAbsPath(d)))
	wantFSOK(t, second(FS.Ext(file+".txt")))

	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	if err := os.Chmod(file, 0o000); err != nil {
		t.Fatal(err)
	}
	for _, check := range []func(string) (bool, *wrapper){FS.IsReadable, FS.IsWritable, FS.IsExecutable} {
		_, r := check(file)
		wantFSFailure(t, r, 403, ReasonCodePermissionDenied, CategoryAuthorization)
	}
}

// second drops the first result of a two-value call.
func second[T any](_ T, r *wrapper) *wrapper { return r }

func TestFS_Failures(t *testing.T) {
	d := t.TempDir()
	file, full := filepath.Join(d, "f"), filepath.Join(d, "full")
	wantFSOK(t, second(FS.WriteString(file, "x")))
	wantFSOK(t, second(FS.AtomicWriteBytes(filepath.Join(full, "child"), []byte("x"))))
	long := filepath.Join(d, strings.Repeat("n", 400))

	_, r := FS.FileSize(filepath.Join(d, "missing"))
	wantFSFailure(t, r, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	_, r = FS.OpenFile(file, FileOpenFlags(os.O_CREATE|os.O_EXCL|os.O_WRONLY), 0o600)
	wantFSFailure(t, r, 409, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle)
	_, r = FS.Move(filepath.Join(d, "f"), full)
	if !r.IsError() {
		t.Error("Move onto a directory succeeded")
	}
	_, r = FS.CreateSubDirs(0o700, "", "s")
	wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
	if runtime.GOOS != "windows" {
		_, r = FS.ReadBytes(d)
		wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
		_, r = FS.ReadBytes(filepath.Join(file, "below"))
		wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
		_, r = FS.ReadBytes(long)
		wantFSFailure(t, r, 400, ReasonCodeFilenameTooLong, CategoryValidation)
		if err := os.Mkdir(filepath.Join(d, "other"), 0o755); err != nil {
			t.Fatal(err)
		}
		// os.Rename reports any rename onto a directory as "file exists".
		_, r = FS.Move(filepath.Join(d, "other"), full)
		wantFSFailure(t, r, 409, ReasonCodeFileAlreadyExists, CategoryResourceLifecycle)
		_, r = FS.RemoveFileIfExist(full)
		wantFSFailure(t, r, 409, ReasonCodeResourceConflict, CategoryConcurrencyIdempotency)
	}
}

func TestFS_PartialResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "long")
	if err := os.WriteFile(path, []byte("ok\n"+strings.Repeat("x", 1<<17)), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, r := FS.ReadLines(path)
	if !r.IsError() || len(lines) != 1 || lines[0] != "ok" {
		t.Errorf("lines = %d, error = %v", len(lines), r.Cause())
	}
}

func TestFS_PermissionDenied(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mode bits do not restrict this user")
	}
	d := t.TempDir()
	locked := filepath.Join(d, "locked")
	file := filepath.Join(locked, "f")
	wantFSOK(t, second(FS.AtomicWriteBytes(file, []byte("x"))))
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o700)

	ops := map[string]func() *wrapper{
		"ReadBytes":         func() *wrapper { return second(FS.ReadBytes(file)) },
		"WriteString":       func() *wrapper { return second(FS.WriteString(file, "y")) },
		"AtomicWriteBytes":  func() *wrapper { return second(FS.AtomicWriteBytes(file, nil)) },
		"RemoveFileIfExist": func() *wrapper { return second(FS.RemoveFileIfExist(file)) },
		"RemoveDirIfExist":  func() *wrapper { return second(FS.RemoveDirIfExist(file)) },
		"ListDir":           func() *wrapper { return second(FS.ListDir(locked)) },
		"Move":              func() *wrapper { return second(FS.Move(file, filepath.Join(d, "moved"))) },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			r := op()
			wantFSFailure(t, r, 403, ReasonCodePermissionDenied, CategoryAuthorization)
			if !errors.Is(r, fs.ErrPermission) {
				t.Errorf("errors.Is = false: %v", r.Cause())
			}
		})
	}
	// The mode was not widened to get around the error.
	if info, err := os.Stat(locked); err != nil || info.Mode().Perm() != 0 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
}

func TestFS_FileBackedTypes(t *testing.T) {
	d := t.TempDir()
	res, r := FS.NewResource()
	wantFSOK(t, r)
	res, r = FS.ResourceFromReader(res.WithName("a.txt"), strings.NewReader("payload"))
	wantFSOK(t, r)
	defer res.Close()
	if got, r := FS.ResourceReadAll(res); got != "payload" || r.IsError() {
		t.Errorf("ResourceReadAll = %q", got)
	}
	wantFSOK(t, second(FS.ResourceRewind(res)))
	var buf bytes.Buffer
	if n, r := FS.ResourceCopyTo(res, &buf); n != 7 || r.IsError() {
		t.Errorf("ResourceCopyTo = %d", n)
	}

	empty, _ := FS.NewResource()
	_, r = FS.ResourceReadAll(empty)
	wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
	_, r = FS.ResourceFromPath(empty, filepath.Join(d, "missing"), false)
	wantFSFailure(t, r, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	for _, r := range []*wrapper{
		second(FS.ResourceFromPath(nil, "p", false)),
		second(FS.ResourceFromFile(nil, nil)),
		second(FS.ResourceFromReader(nil, nil)),
		second(FS.ResourceFromTempFile(nil, nil)),
		second(FS.ResourceRewind(nil)),
		second(FS.TempFileStat(nil)),
		second(FS.SafeWriterOverwrite(nil, nil)),
		second(FS.SafeWriterWriteBytes(nil, nil)),
		second(FS.SafeWriterWriteString(nil, "")),
	} {
		wantFSFailure(t, r, 400, ReasonCodeInvalidRequest, CategoryValidation)
	}

	_, r = FS.ResourceFromTempFile(empty, func(w io.Writer) error { return fs.ErrPermission })
	wantFSFailure(t, r, 403, ReasonCodePermissionDenied, CategoryAuthorization)

	tmp, r := FS.NewTempFileAt(d, "t-*")
	wantFSOK(t, r)
	defer tmp.Close()
	if info, r := FS.TempFileStat(tmp); r.IsError() || info.Size() != 0 {
		t.Error("TempFileStat failed")
	}
	writer, r := FS.NewSafeFileWriter(filepath.Join(d, "w"))
	wantFSOK(t, r)
	wantFSOK(t, second(FS.SafeWriterOverwrite(writer, []byte("a"))))
	wantFSOK(t, second(FS.SafeWriterWriteString(writer, "b")))
	wantFSOK(t, second(FS.SafeWriterWriteBytes(writer, []byte("c"))))
}

func TestFS_SuccessResponseIsIndependentAndUsable(t *testing.T) {
	_, a := FS.BaseName("x/a")
	_, b := FS.BaseName("x/b")
	a.WithMessage("changed").WithRequestID("id")
	if b.Message() != "" || a.Meta().RequestID() != "id" || a.JSON() == "" {
		t.Errorf("responses share state: %s", b.JSON())
	}
	if errors.Unwrap(b) != nil {
		t.Error("Unwrap of a success must be nil")
	}

	var wg sync.WaitGroup
	path := filepath.Join(t.TempDir(), "c")
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, w := FS.AppendString(path, "x")
			_, r := FS.ReadString(path)
			if w.IsError() || r.IsError() {
				t.Error("concurrent use failed")
			}
		}()
	}
	wg.Wait()
}

// A nested response keeps its scrubber when it becomes another one's error.
func TestFS_UnwrapKeepsNestedScrubbing(t *testing.T) {
	scrub := NewScrubberConfig().RedactRegex(`hunter2`).MustBuild()
	inner := New().WithHeader(InternalServerError).WithScrubber(scrub).WithErrorAck(errors.New("password hunter2"))
	outer := New().WithHeader(InternalServerError).WithErrorAck(inner)
	if out := outer.JSON(); strings.Contains(out, "hunter2") {
		t.Errorf("nested scrubber bypassed: %s", out)
	}
}

// Every exported function of the file system part of sysx is either exposed on
// FS or listed as excluded, so new ones cannot be forgotten.
func TestFS_CoversSysx(t *testing.T) {
	excluded := map[string]bool{"SafeRemove": true, "SafeRemoveAll": true} // discard errors
	methods := reflect.TypeOf(FS)
	for _, name := range []string{"file.go", "dir.go", "path.go", "opread.go", "opwrite.go", "opopen.go", "resource.go", "tempfile.go", "memblob.go", "mime.go", "walk.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("pkg", "sysx", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || strings.HasPrefix(fn.Name.Name, "Must") || excluded[fn.Name.Name] {
				continue
			}
			if _, ok := methods.MethodByName(fn.Name.Name); !ok {
				t.Errorf("sysx.%s (%s) is neither on FS nor excluded", fn.Name.Name, name)
			}
		}
	}
}
