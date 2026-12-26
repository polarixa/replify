# File system operations

> Read, write and manage files through `replify.FS`: every call returns its result and a ready response, with the status for the error and no file system path in it.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

`replify.FS` exposes the helpers of `pkg/sysx`, so you need no extra import. It has no state and is safe for concurrent use.

## Prerequisites

- Go 1.24 or later.
- Standard library only.

## Install

```bash
go mod init example
go get github.com/polarixa/replify
```

## Quickstart

Save as `main.go`, then run `go run .`:

```go
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/polarixa/replify"
)

func main() {
	dir, err := os.MkdirTemp("", "fs-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "greeting.txt")

	// Every method returns its result and a response that is never nil.
	if _, w := replify.FS.WriteString(path, "hello, replify"); w.IsError() {
		log.Println(w)
		return
	}
	content, w := replify.FS.ReadString(path)
	fmt.Println(w.StatusCode(), content)

	_, w = replify.FS.ReadString(filepath.Join(dir, "missing.txt"))
	fmt.Println(w.StatusCode(), w.Message(), errors.Is(w, fs.ErrNotExist))
}
```

Output:

```text
200 hello, replify
404 ReadString: file not found true
```

## Usage

The snippets below leave out error handling; check `w.IsError()` after every call.

### The response

```go
content, w := replify.FS.ReadString(path)
w.IsError()      // test this, never w != nil
w.StatusCode()   // 200, 403, 404, ...
w.WriteJSON(rw)  // safe to send: no paths
w.ReplyPtr()     // *replify.R, to declare in your own signatures
```

### Read

```go
text, w := replify.FS.ReadString(path)     // whole file, in memory
last, w := replify.FS.Tail(path, 10)       // last 10 lines
_, w = replify.FS.StreamLines(path, func(line string) error { // one line at a time
    return nil
})
```

### Write

```go
_, w := replify.FS.WriteString(path, "v1")              // create or replace
_, w = replify.FS.AtomicWriteBytes(path, data)          // readers never see part of it
_, w = replify.FS.AppendString(path, "line\n")          // append
```

### Directories, copy and remove

```go
_, w := replify.FS.CreateDir("a/b")        // with parents
names, w := replify.FS.ListDir("a")        // sorted
_, w = replify.FS.CopyDir("a", "backup")   // replaces files that exist
_, w = replify.FS.Move("backup", "old")
_, w = replify.FS.RemoveDir("old")         // recursive delete
```

### Ask questions

A `false` answer is a failed response that says why:

```go
ok, w := replify.FS.IsDir("notes.txt")  // false, 400
ok, w = replify.FS.FileExists("nope")   // false, 404
```

The answer can be stale by the time you use it, so prefer to do the operation and check its response.

## Behavior to know

### Errors

| Error                               | Status | Reason code              |
| ----------------------------------- | ------ | ------------------------ |
| Permission denied                   | 403    | `PERMISSION_DENIED`      |
| Read-only file system or media      | 403    | `OPERATION_FORBIDDEN`    |
| Does not exist                      | 404    | `FILE_NOT_FOUND`         |
| Already exists                      | 409    | `FILE_ALREADY_EXISTS`    |
| Directory not empty                 | 409    | `RESOURCE_CONFLICT`      |
| Busy or locked                      | 423    | `RESOURCE_LOCKED`        |
| Name too long                       | 400    | `FILENAME_TOO_LONG`      |
| Invalid argument or wrong file type | 400    | `INVALID_REQUEST`        |
| Disk full or quota exceeded         | 507    | `STORAGE_QUOTA_EXCEEDED` |
| Too many open files                 | 503    | `STORAGE_UNAVAILABLE`    |
| Anything else                       | 500    | `INTERNAL_ERROR`         |

`errors.Is(w, fs.ErrNotExist)` and `errors.As(w, &pathErr)` work on the response. `w.Cause()` and `w.Error()` return only the root cause; the path is in the `*fs.PathError` or `*os.LinkError`. Keep it on the server.

### Safety

- No method restricts paths to a base directory: `..`, absolute paths and symbolic links are followed.
- Most writes create files with mode 0644 and `CreateDir` uses 0755, before the umask. `WriteLines` and `Touch` use 0666, temporary files 0600, and `AtomicWriteBytes` sets exactly 0644 whatever the umask.
- `RemoveDir`, `RemoveDirIfExist` and `ClearDir` are recursive. `Write*`, `Copy*`, `TruncateFile` and `Move` replace data.

### Surprises

- `ReadLines`, `Head` and `StreamLines` fail on a line over 64 KiB, with status 500.
- `Tail` with `n <= 0` does not open the file, so a missing file is not reported.
- `ResourceFromPath` with `autoClose` set to `true` leaves content that cannot be read. Pass `false`.
- `ResourceCopyTo` and `ResourceDrain` read from the current position. Rewind first.
- A `SafeFileWriter` coordinates only the writes made through that value.
- Calling `AtomicOpenFile` again for a file you hold with a write lock deadlocks.
- Every call builds a response. In a hot loop, use `path/filepath` for path helpers.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .`. All were also run with `go run -race .`. The output under each program is what it printed when it was run for this guide.

### 1. Serve files by a name from the client

```go
// A download endpoint that accepts untrusted names. FS does not confine paths,
// so the handler rejects names that are not local. This does not guard against
// symbolic links inside the folder: use os.Root if users can create them.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"

	"github.com/polarixa/replify"
)

func download(dir string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		if !filepath.IsLocal(name) {
			replify.New().BadRequest().WithMessage("invalid file name").WriteJSON(rw)
			return
		}
		content, w := replify.FS.ReadString(filepath.Join(dir, name))
		if w.IsError() {
			w.WriteJSON(rw) // safe to send: it holds no path
			return
		}
		w.WithBody(map[string]string{"content": content}).WriteJSON(rw)
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "files-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, w := replify.FS.WriteString(filepath.Join(dir, "a.txt"), "alpha"); w.IsError() {
		return w
	}

	srv := httptest.NewServer(download(dir))
	defer srv.Close()
	for _, name := range []string{"a.txt", "b.txt", "../secret"} {
		res, err := http.Get(srv.URL + "?name=" + url.QueryEscape(name))
		if err != nil {
			return err
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		reply, err := replify.UnwrapJSON(string(body))
		if err != nil {
			return err
		}
		if reply.IsError() {
			fmt.Printf("%-10s %d %s\n", name, res.StatusCode, reply.Message())
			continue
		}
		fmt.Printf("%-10s %d %v\n", name, res.StatusCode, reply.Body())
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
a.txt      200 {"content":"alpha"}
b.txt      404 ReadString: file not found
../secret  400 invalid file name
```

### 2. Replace a settings file while it is being read (race)

```go
// A settings file replaced atomically while readers use it: every read sees one
// complete version, never a partial one. Run with -race.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/polarixa/replify"
)

func run() error {
	dir, err := os.MkdirTemp("", "conf-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "conf", "settings")

	old, updated := strings.Repeat("a", 64<<10), strings.Repeat("b", 64<<10)
	if _, w := replify.FS.AtomicWriteBytes(path, []byte(old)); w.IsError() {
		return w // parent folders are created for you
	}

	var wg sync.WaitGroup
	var torn, failed atomic.Int32
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%10 == 0 {
				if _, w := replify.FS.AtomicWriteBytes(path, []byte(updated)); w.IsError() {
					failed.Add(1)
				}
				return
			}
			content, w := replify.FS.ReadString(path)
			switch {
			case w.IsError():
				failed.Add(1)
			case content != old && content != updated:
				torn.Add(1)
			}
		}()
	}
	wg.Wait()
	fmt.Println("partial reads:", torn.Load(), "failures:", failed.Load())
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
partial reads: 0 failures: 0
```

### 3. Store a large upload

```go
// A large upload is read into a Resource, which spills to a temporary file above
// a threshold, and is then stored. Close removes the spill file.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
)

func store(dir string, upload io.Reader) (err error) {
	res, _ := replify.FS.NewResource() // never fails
	defer func() { err = errors.Join(err, res.Close()) }()
	res.WithName("report.csv").WithTempDir(dir).WithSpillThreshold(1 << 10)

	if _, w := replify.FS.ResourceFromReader(res, upload); w.IsError() {
		return w
	}
	fmt.Println("size:", res.Size(), "on disk:", res.ActualPath() != "")

	// ResourceCopyTo reads from the current position, so rewind first.
	if _, w := replify.FS.ResourceRewind(res); w.IsError() {
		return w
	}
	out, w := replify.FS.OpenFile(filepath.Join(dir, res.Name()), replify.CWT, 0o600)
	if w.IsError() {
		return w
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	n, w := replify.FS.ResourceCopyTo(res, out)
	if w.IsError() {
		return w
	}
	fmt.Println("stored:", n)
	return nil
}

func run() error {
	dir, err := os.MkdirTemp("", "upload-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := store(dir, strings.NewReader(strings.Repeat("x", 5000))); err != nil {
		return err
	}
	names, w := replify.FS.ListDirFiles(dir)
	if w.IsError() {
		return w
	}
	fmt.Println("left in folder:", names)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
size: 5000 on disk: true
stored: 5000
left in folder: [report.csv]
```

### 4. Load settings, creating defaults on first start

`errors.Is` separates "the file is not there" from every other failure.

```go
// Load settings at startup: a missing file means "use the defaults and write
// them", but any other failure must stop the service.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/polarixa/replify"
)

type Config struct {
	Addr    string `json:"addr"`
	Workers int    `json:"workers"`
}

func load(path string) (Config, error) {
	cfg := Config{Addr: ":8080", Workers: 4}

	data, w := replify.FS.ReadBytes(path)
	switch {
	case errors.Is(w, fs.ErrNotExist):
		out, err := json.Marshal(cfg)
		if err != nil {
			return cfg, err
		}
		if _, w := replify.FS.AtomicWriteBytes(path, out); w.IsError() {
			return cfg, w
		}
		fmt.Println("created defaults")
		return cfg, nil
	case w.IsError():
		return cfg, w // for example permission denied: do not guess
	}
	return cfg, json.Unmarshal(data, &cfg)
}

func run() error {
	dir, err := os.MkdirTemp("", "cfg-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "etc", "app.json")

	for range 2 {
		cfg, err := load(path)
		if err != nil {
			return err
		}
		fmt.Printf("%+v\n", cfg)
	}
	// A folder where the file should be is not "missing".
	_, err = load(filepath.Dir(path))
	fmt.Println("folder as config fails:", err != nil)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
created defaults
{Addr::8080 Workers:4}
{Addr::8080 Workers:4}
folder as config fails: true
```

### 5. An audit log shared by request handlers (race)

Every goroutine uses the same `SafeFileWriter`; two writers for one file would not be coordinated. `WithPerm` keeps a newly created log private.

```go
// An audit trail shared by many request goroutines, with the latest entries
// served to an operator. One SafeFileWriter is shared by all of them.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"

	"github.com/polarixa/replify"
)

func run() error {
	dir, err := os.MkdirTemp("", "audit-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "audit.log")

	writer, _ := replify.FS.NewSafeFileWriter(path) // never fails
	writer.WithPerm(0o600)                          // audit data is private

	var wg sync.WaitGroup
	var failed atomic.Int32
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			line := fmt.Sprintf("request=%03d action=login\n", i)
			if _, w := replify.FS.SafeWriterWriteString(writer, line); w.IsError() {
				failed.Add(1)
			}
		}()
	}
	wg.Wait()
	if _, w := replify.FS.SafeWriterWriteString(writer, "shutdown\n"); w.IsError() {
		return w
	}

	count, w := replify.FS.CountLines(path)
	if w.IsError() {
		return w
	}
	last, w := replify.FS.Tail(path, 1)
	if w.IsError() {
		return w
	}
	mode, w := replify.FS.FileMode(path)
	if w.IsError() {
		return w
	}
	fmt.Println("failed:", failed.Load(), "lines:", count, "last:", last, "mode:", mode)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
failed: 0 lines: 201 last: [shutdown] mode: -rw-------
```

### 6. Backups with retention

`CopyDir` is not atomic, so copy to a staging name and `Move` it into place. `RemoveDir` deletes recursively: build its argument only from a folder your program owns.

```go
// A nightly backup: copy the data folder to a staging name, publish it with one
// rename, and keep only the newest backups.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/polarixa/replify"
)

const keep = 2

func backup(data, backups, day string) error {
	staging := filepath.Join(backups, ".staging")
	// Clear what an interrupted run may have left.
	if _, w := replify.FS.RemoveDirIfExist(staging); w.IsError() {
		return w
	}
	if _, w := replify.FS.CopyDir(data, staging); w.IsError() {
		return w
	}
	// Readers see a backup only when it is complete.
	if _, w := replify.FS.Move(staging, filepath.Join(backups, day)); w.IsError() {
		return w
	}

	days, w := replify.FS.ListDirDirs(backups) // sorted, so oldest first
	if w.IsError() {
		return w
	}
	for _, old := range days[:max(0, len(days)-keep)] {
		if _, w := replify.FS.RemoveDir(filepath.Join(backups, old)); w.IsError() {
			return w
		}
	}
	return nil
}

func run() error {
	root, err := os.MkdirTemp("", "backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	data, backups := filepath.Join(root, "data"), filepath.Join(root, "backups")
	if _, w := replify.FS.CreateDirs(0o750, data, backups); w.IsError() {
		return w
	}
	if _, w := replify.FS.WriteString(filepath.Join(data, "users.csv"), "id,name\n"); w.IsError() {
		return w
	}

	for _, day := range []string{"2026-01-01", "2026-01-02", "2026-01-03"} {
		if err := backup(data, backups, day); err != nil {
			return err
		}
	}
	days, w := replify.FS.ListDirDirs(backups)
	if w.IsError() {
		return w
	}
	fmt.Println("kept:", days)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
kept: [2026-01-02 2026-01-03]
```

### 7. Import a file line by line and report bad data

```go
// Import a CSV one line at a time. The handler's own error stops the scan; the
// response reports it as 500, so map it to the status you want the client to see.
package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
)

var errBadRow = errors.New("row needs two fields")

func importFile(path string) http.HandlerFunc {
	return func(rw http.ResponseWriter, _ *http.Request) {
		rows := 0
		_, w := replify.FS.StreamLines(path, func(line string) error {
			if len(strings.Split(line, ",")) != 2 {
				return fmt.Errorf("line %d: %w", rows+1, errBadRow)
			}
			rows++
			return nil
		})
		switch {
		case errors.Is(w, errBadRow): // the data is wrong, not the server
			replify.New().UnprocessableEntity().
				WithMessagef("import stopped, rows read: %d: %v", rows, errBadRow).
				WriteJSON(rw)
		case w.IsError():
			w.WriteJSON(rw)
		default:
			replify.New().OK().WithMessagef("imported %d rows", rows).WriteJSON(rw)
		}
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "import-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	good, bad := filepath.Join(dir, "good.csv"), filepath.Join(dir, "bad.csv")
	if _, w := replify.FS.WriteLines(good, []string{"1,ada", "2,linus"}); w.IsError() {
		return w
	}
	if _, w := replify.FS.WriteLines(bad, []string{"1,ada", "broken"}); w.IsError() {
		return w
	}

	for _, path := range []string{good, bad, filepath.Join(dir, "none.csv")} {
		rec := httptest.NewRecorder()
		importFile(path)(rec, httptest.NewRequest(http.MethodPost, "/import", nil))
		reply, err := replify.UnwrapJSON(rec.Body.String())
		if err != nil {
			return err
		}
		fmt.Println(rec.Code, reply.Message())
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
200 imported 2 rows
422 import stopped, rows read: 1: row needs two fields
404 StreamLines: file not found
```

### 8. Process an inbox folder

A processed file leaves the inbox, so it is not handled twice by a later run. `Move` replaces a file of the same name in `done` or `failed`; add a timestamp if you must keep every copy. The program handles one worker: several workers on one inbox need their own coordination.

```go
// An inbox worker: each dropped file is processed once, then moved to done, or
// to failed so that one bad file does not block the rest.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
)

func process(path string) error {
	text, w := replify.FS.ReadString(path)
	if w.IsError() {
		return w
	}
	if !strings.HasPrefix(text, "order:") {
		return fmt.Errorf("not an order file")
	}
	return nil
}

func drain(inbox, done, failed string) error {
	names, w := replify.FS.ListDirFiles(inbox) // sorted; skips links and folders
	if w.IsError() {
		return w
	}
	for _, name := range names {
		from := filepath.Join(inbox, name)
		to, result := done, "done"
		if err := process(from); err != nil {
			to, result = failed, "failed: "+err.Error()
		}
		if _, w := replify.FS.Move(from, filepath.Join(to, name)); w.IsError() {
			return w // stop: otherwise the file would be processed again
		}
		fmt.Println(name, result)
	}
	return nil
}

func run() error {
	root, err := os.MkdirTemp("", "inbox-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	inbox, done, failed := filepath.Join(root, "inbox"), filepath.Join(root, "done"), filepath.Join(root, "failed")
	if _, w := replify.FS.CreateDirs(0o750, inbox, done, failed); w.IsError() {
		return w
	}
	for name, body := range map[string]string{"a.txt": "order:1", "b.txt": "junk", "c.txt": "order:2"} {
		if _, w := replify.FS.WriteString(filepath.Join(inbox, name), body); w.IsError() {
			return w
		}
	}
	if err := drain(inbox, done, failed); err != nil {
		return err
	}
	empty, w := replify.FS.IsDirEmpty(inbox)
	fmt.Println("inbox empty:", empty, w.StatusCode())
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
a.txt done
b.txt failed: not an order file
c.txt done
inbox empty: true 200
```

### 9. Find duplicate files

```go
// Find duplicate files: compare sizes first, and hash only the files that share
// a size, so most files are never read.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/polarixa/replify"
)

func duplicates(dir string) error {
	names, w := replify.FS.ListDirFiles(dir)
	if w.IsError() {
		return w
	}
	bySize := map[int64][]string{}
	for _, name := range names {
		size, w := replify.FS.FileSize(filepath.Join(dir, name))
		if w.IsError() {
			return w
		}
		bySize[size] = append(bySize[size], name)
	}

	first := map[string]string{} // checksum to the first file that had it
	for _, name := range names {
		path := filepath.Join(dir, name)
		size, w := replify.FS.FileSize(path)
		if w.IsError() {
			return w
		}
		if len(bySize[size]) < 2 {
			continue
		}
		sum, w := replify.FS.FileSHA256(path) // streams the file
		if w.IsError() {
			return w
		}
		if original, ok := first[sum]; ok {
			human, _ := replify.FS.HumanizeBytes(size) // fails only for a negative size
			fmt.Printf("%s duplicates %s (%s)\n", name, original, human)
			continue
		}
		first[sum] = name
	}
	return nil
}

func run() error {
	dir, err := os.MkdirTemp("", "dup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	files := map[string]string{"a.bin": "same content", "b.bin": "same content", "c.bin": "diff content", "d.bin": "x"}
	for name, body := range files {
		if _, w := replify.FS.WriteString(filepath.Join(dir, name), body); w.IsError() {
			return w
		}
	}
	return duplicates(dir)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
b.bin duplicates a.bin (12 B)
```

### 10. A sequence number safe across requests (race)

`AtomicOpenFile` holds the lock until `Close`, so the read and the write cannot interleave. On Unix the lock is advisory: every process that changes the file must take it too. The write is not atomic, so a crash part way through it could leave a damaged number.

```go
// A persistent invoice number. Reading and writing happen under one exclusive
// lock, so two requests never get the same number. Run with -race.
package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/polarixa/replify"
)

func next(path string) (n int, err error) {
	f, w := replify.FS.AtomicOpenFile(path, replify.CRW, 0o600) // blocks until free
	if w.IsError() {
		return 0, w
	}
	// Close releases the lock. Do not open the same path again before it.
	defer func() { err = errors.Join(err, f.Close()) }()

	data, err := io.ReadAll(f)
	if err != nil {
		return 0, err
	}
	if len(data) > 0 {
		if n, err = strconv.Atoi(string(data)); err != nil {
			return 0, err
		}
	}
	n++
	// The number only grows, so writing from the start overwrites all of it.
	_, err = f.WriteAt([]byte(strconv.Itoa(n)), 0)
	return n, err
}

func run() error {
	dir, err := os.MkdirTemp("", "seq-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "invoice.seq")

	var wg sync.WaitGroup
	numbers := make([]int, 50)
	errs := make([]error, 50)
	for i := range numbers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			numbers[i], errs[i] = next(path)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	unique := map[int]bool{}
	for _, n := range numbers {
		unique[n] = true
	}
	last, w := replify.FS.ReadString(path)
	if w.IsError() {
		return w
	}
	fmt.Println("unique:", len(unique), "last:", last)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
unique: 50 last: 50
```

### 11. Download a report as an attachment

```go
// Download a stored report as an attachment, streamed from disk with the media
// type taken from its name. The client chooses an ID, never a path.
package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"

	"github.com/polarixa/replify"
)

func download(dir string, reports map[string]string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		name, ok := reports[r.PathValue("id")]
		if !ok {
			replify.New().NotFound().WithMessage("no such report").WriteJSON(rw)
			return
		}
		res, _ := replify.FS.NewResource() // never fails
		if _, w := replify.FS.ResourceFromPath(res, filepath.Join(dir, name), false); w.IsError() {
			w.WriteJSON(rw) // 404 if the file has gone
			return
		}
		defer res.Close() // keeps the file

		rw.Header().Set("Content-Type", res.ContentType())
		rw.Header().Set("Content-Length", strconv.FormatInt(res.Size(), 10))
		rw.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(res.Name()))
		if _, w := replify.FS.ResourceCopyTo(res, rw); w.IsError() {
			// The headers are sent, so the status cannot change: only log.
			log.Println("download interrupted:", w)
		}
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "reports-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if _, w := replify.FS.WriteString(filepath.Join(dir, "march.csv"), "day,total\n1,42\n"); w.IsError() {
		return w
	}

	mux := http.NewServeMux()
	mux.Handle("GET /reports/{id}", download(dir, map[string]string{"7": "march.csv", "8": "april.csv"}))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, id := range []string{"7", "8", "9"} {
		res, err := http.Get(srv.URL + "/reports/" + id)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode == http.StatusOK {
			fmt.Printf("%s %d %s %q\n", id, res.StatusCode, res.Header.Get("Content-Disposition"), body)
			continue
		}
		reply, err := replify.UnwrapJSON(string(body))
		if err != nil {
			return err
		}
		fmt.Println(id, res.StatusCode, reply.Message())
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
```

Output:

```text
7 200 attachment; filename="march.csv" "day,total\n1,42\n"
8 404 ResourceFromPath: file not found
9 404 no such report
```

## Troubleshooting

| Symptom                             | Check                                                                                            |
| ----------------------------------- | ------------------------------------------------------------------------------------------------ |
| `IsError` is true for a simple "no" | Expected: a `false` predicate is a failed response. Use the returned `bool` for the answer.      |
| 404 on a write                      | The parent directory is missing. `WriteBytes`, `WriteString` and `AppendBytes` do not create it. |
| 409 from `RemoveFileIfExist`        | The directory is not empty. Use `RemoveDirIfExist` if you mean to delete its contents.           |
| 500 from `StreamLines`              | Your handler returned an error, or a line is over 64 KiB.                                        |
| Reading a resource returns an error | It was loaded with `autoClose` set to `true`, or already closed.                                 |
| The log shows no path               | `w.Error()` has only the root cause. Use `errors.As` with `*fs.PathError`.                       |

## More

- [API reference](../api/filex.md) · [Design](../design/filex.md)
- Runnable examples: `examples/68_fs_quickstart` to `examples/82_fs_http_service`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
