# File system API

The file operations of `pkg/sysx` as methods of `replify.FS`, each returning its result and a response.

**Source:** `filex.go`, `filex_errors*.go` · **Examples:** `examples/68_fs_quickstart` to `examples/82_fs_http_service`

## Calling convention

Every method returns `(result, response)`. The response is never nil.

```go
content, w := replify.FS.ReadString("config.yaml")
if w.IsError() {
	return w // the response is an error value
}
```

- Test with `w.IsError()`, never `w != nil`: a successful response is non-nil too.
- `w.ReplyPtr()` gives a `*replify.R`; `w.WriteJSON(rw)` sends it over HTTP.
- On failure the result holds whatever was produced before the failure.
- `replify.FS` has no state and is safe for concurrent use.
- No method restricts paths to a base directory. Check untrusted names with `filepath.IsLocal`, or use `os.Root`.

## Example responses

A missing file (`replify.FS.ReadString("/nonexistent/zz")`):

```json
{
  "header": { "code": 404, "text": "Not Found", "type": "Client Error" },
  "issue": {
    "fingerprint": "IFP-972DB1",
    "id": "ISS-AD2A7976",
    "message": "file not found"
  },
  "message": "ReadString: file not found",
  "meta": {
    "api_version": "v0.0.1",
    "locale": "en_US",
    "request_id": "dcntt3n9djiv30t5bl2g",
    "requested_time": "2026-12-26T15:34:38.988106Z"
  },
  "reason": { "category": "RESOURCE_LIFECYCLE", "code": "FILE_NOT_FOUND" },
  "status_code": 404
}
```

A success (`replify.FS.BaseName("a/b")`); the result is returned separately, not in the body:

```json
{
  "header": { "code": 200, "text": "OK", "type": "Successful" },
  "meta": {
    "api_version": "v0.0.1",
    "locale": "en_US",
    "request_id": "dcntt3n9djiv30t5bl30",
    "requested_time": "2026-12-26T15:34:38.988845Z"
  },
  "status_code": 200
}
```

## Errors

The first matching row wins.

| Condition                                                              | Status | Reason code              | Category                   | Message                      |
| ---------------------------------------------------------------------- | ------ | ------------------------ | -------------------------- | ---------------------------- |
| Read-only file system                                                  | 403    | `OPERATION_FORBIDDEN`    | `AUTHORIZATION_PERMISSION` | file system is read-only     |
| Directory not empty                                                    | 409    | `RESOURCE_CONFLICT`      | `CONCURRENCY_IDEMPOTENCY`  | directory is not empty       |
| File busy or locked                                                    | 423    | `RESOURCE_LOCKED`        | `CONCURRENCY_IDEMPOTENCY`  | file is in use or locked     |
| `fs.ErrPermission`                                                     | 403    | `PERMISSION_DENIED`      | `AUTHORIZATION_PERMISSION` | permission denied            |
| `fs.ErrNotExist`                                                       | 404    | `FILE_NOT_FOUND`         | `RESOURCE_LIFECYCLE`       | file not found               |
| `fs.ErrExist`                                                          | 409    | `FILE_ALREADY_EXISTS`    | `RESOURCE_LIFECYCLE`       | file already exists          |
| Name too long                                                          | 400    | `FILENAME_TOO_LONG`      | `VALIDATION`               | file name is too long        |
| `fs.ErrInvalid`, `ErrNilResource`, invalid argument or wrong file type | 400    | `INVALID_REQUEST`        | `VALIDATION`               | invalid file system request  |
| Disk full or quota exceeded                                            | 507    | `STORAGE_QUOTA_EXCEEDED` | `SYSTEM`                   | insufficient storage         |
| Too many open files                                                    | 503    | `STORAGE_UNAVAILABLE`    | `SYSTEM`                   | too many open files          |
| Anything else, including a handler or producer error                   | 500    | `INTERNAL_ERROR`         | `SYSTEM`                   | file system operation failed |

`message` is `<Method>: <message>`. Error text and paths are never serialized.

### Inspecting errors in server code

```go
_, w := replify.FS.ReadString(path)
if errors.Is(w, fs.ErrNotExist) {
	// handle a missing file
}
var pathErr *fs.PathError
if errors.As(w, &pathErr) {
	log.Printf("%s %s: %v", pathErr.Op, pathErr.Path, pathErr.Err)
}
```

`w.Cause()` and `w.Error()` return only the root cause, without the path. `Move` can report an `*os.LinkError` instead.

### Predicate answers

| `false` because                                                               | Status                               |
| ----------------------------------------------------------------------------- | ------------------------------------ |
| The path is missing                                                           | 404                                  |
| Looking it up is denied                                                       | 403                                  |
| Wrong kind of entry (`DirExists`, `IsDir`, `IsFile`, `IsSymlink`, `IsBinary`) | 400                                  |
| No permission (`IsReadable`, `IsWritable`, `IsExecutable`)                    | 403 (`IsExecutable` on Windows: 400) |
| Directory has entries (`IsDirEmpty`, `IsSafeDirEmpty`)                        | 409                                  |
| Relative path (`IsAbsPath`)                                                   | 400                                  |

## Public symbols

### Checks

A `false` answer is a failed response; see [Predicate answers](#predicate-answers).

| Method           | Signature                        | Description                                                      |
| ---------------- | -------------------------------- | ---------------------------------------------------------------- |
| `FileExists`     | `(path string) (bool, *wrapper)` | Anything exists at the path                                      |
| `DirExists`      | `(path string) (bool, *wrapper)` | The path is a directory                                          |
| `IsFile`         | `(path string) (bool, *wrapper)` | The path is a regular file                                       |
| `IsDir`          | `(path string) (bool, *wrapper)` | Same as `DirExists`                                              |
| `IsSymlink`      | `(path string) (bool, *wrapper)` | The path itself is a symbolic link (not followed)                |
| `IsExecutable`   | `(path string) (bool, *wrapper)` | Unix: owner execute bit. Windows: executable extension. Advisory |
| `IsReadable`     | `(path string) (bool, *wrapper)` | Unix: owner read bit. Windows: opens the file. Advisory          |
| `IsWritable`     | `(path string) (bool, *wrapper)` | Can be opened for writing. Advisory                              |
| `IsBinary`       | `(path string) (bool, *wrapper)` | A NUL byte in the first 8 KiB read                               |
| `IsDirEmpty`     | `(path string) (bool, *wrapper)` | The directory has no entries                                     |
| `IsSafeDirEmpty` | `(path string) (bool, *wrapper)` | Behaves like `IsDirEmpty`                                        |

### Metadata

Symbolic links are followed. The result is zero on failure.

| Method        | Signature                               | Description                                       |
| ------------- | --------------------------------------- | ------------------------------------------------- |
| `FileSize`    | `(path string) (int64, *wrapper)`       | Size in bytes                                     |
| `FileMode`    | `(path string) (os.FileMode, *wrapper)` | Permission bits only                              |
| `FileModTime` | `(path string) (time.Time, *wrapper)`   | Modification time                                 |
| `FileMD5`     | `(path string) (string, *wrapper)`      | Lowercase hex MD5, streamed. Not tamper resistant |
| `FileSHA256`  | `(path string) (string, *wrapper)`      | Lowercase hex SHA-256, streamed                   |

### Reading

`ReadLines`, `Head` and `StreamLines` fail on a line over 64 KiB (`bufio.ErrTooLong`, status 500).

| Method        | Signature                                                    | Description                                                                            |
| ------------- | ------------------------------------------------------------ | -------------------------------------------------------------------------------------- |
| `ReadBytes`   | `(path string) ([]byte, *wrapper)`                           | Whole file, in memory                                                                  |
| `ReadString`  | `(path string) (string, *wrapper)`                           | Whole file as a string, in memory                                                      |
| `ReadLines`   | `(path string) ([]string, *wrapper)`                         | All lines, without line endings                                                        |
| `Head`        | `(path string, n int) ([]string, *wrapper)`                  | First `n` lines; a negative `n` counts as 0                                            |
| `Tail`        | `(path string, n int) ([]string, *wrapper)`                  | Last `n` lines. With `n` <= 0 the file is not opened, so a missing one is not reported |
| `CountLines`  | `(path string) (int, *wrapper)`                              | Number of newline characters                                                           |
| `StreamLines` | `(path string, handler func(string) error) (bool, *wrapper)` | Calls `handler` (not nil) per line; a handler error stops the scan                     |

### Writing

See [Permissions](#permissions) for the mode of new files.

| Method                 | Signature                                                   | Description                                                         |
| ---------------------- | ----------------------------------------------------------- | ------------------------------------------------------------------- |
| `WriteBytes`           | `(path string, data []byte) (bool, *wrapper)`               | Create or replace. Parents are not created. Not atomic              |
| `WriteBytesWithLocked` | `(path string, data []byte) (bool, *wrapper)`               | `WriteBytes`, serialized per path in this process                   |
| `WriteString`          | `(path, content string) (bool, *wrapper)`                   | `WriteBytes` for a string                                           |
| `WriteLines`           | `(path string, lines []string) (bool, *wrapper)`            | Create or replace, one line per element. Not atomic                 |
| `AtomicWriteBytes`     | `(path string, data []byte) (bool, *wrapper)`               | Replace through a synced temporary file and rename. Creates parents |
| `AppendBytes`          | `(path string, data []byte) (bool, *wrapper)`               | Append, creating the file. Parents are not created                  |
| `AppendString`         | `(path, content string) (bool, *wrapper)`                   | `AppendBytes` for a string                                          |
| `AppendOrWriteBytes`   | `(path string, data, sep []byte) (bool, *wrapper)`          | Append with `sep` if the file is not empty. Creates parents         |
| `AppendOrCopyFrom`     | `(path string, src io.Reader, sep []byte) (bool, *wrapper)` | Streaming form; `src` must not be nil. A partial copy stays         |

### Safe writer

Writes are coordinated only through the same `*SafeFileWriter`. A nil writer fails with `ErrNilResource`.

| Method                  | Signature                                           | Description                                       |
| ----------------------- | --------------------------------------------------- | ------------------------------------------------- |
| `NewSafeFileWriter`     | `(path string) (*SafeFileWriter, *wrapper)`         | Writer for a path; does not touch the file system |
| `SafeWriterWriteBytes`  | `(w *SafeFileWriter, data []byte) (bool, *wrapper)` | Append                                            |
| `SafeWriterWriteString` | `(w *SafeFileWriter, s string) (bool, *wrapper)`    | Append a string                                   |
| `SafeWriterOverwrite`   | `(w *SafeFileWriter, data []byte) (bool, *wrapper)` | Atomically replace the file                       |

### Opening

On success the caller closes the file; on failure it is nil.

| Method           | Signature                                                                   | Description                                                             |
| ---------------- | --------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `OpenFile`       | `(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper)` | As `os.OpenFile`; `perm` applies only on creation                       |
| `AtomicOpenFile` | `(path string, flags FileOpenFlags, perm os.FileMode) (*os.File, *wrapper)` | Open and lock until `Close`: exclusive for writing, else shared. Blocks |

### Copy, move, remove

Recursive methods are not atomic.

| Method              | Signature                                    | Description                                                            |
| ------------------- | -------------------------------------------- | ---------------------------------------------------------------------- |
| `CopyFile`          | `(src, dst string) (bool, *wrapper)`         | Copy, replacing the content of `dst`                                   |
| `CopyDir`           | `(src, dst string) (bool, *wrapper)`         | Copy a tree. Rejects `dst` inside `src` and links that leave `src`     |
| `Move`              | `(src, dst string) (bool, *wrapper)`         | Rename, replacing a destination file. Across devices: copy then delete |
| `Touch`             | `(path string) (bool, *wrapper)`             | Create an empty file, or update its times                              |
| `TruncateFile`      | `(path string, size int64) (bool, *wrapper)` | Resize, discarding or zero-filling                                     |
| `RemoveFileIfExist` | `(path string) (bool, *wrapper)`             | Delete a file or empty directory; missing is success                   |

### Directories

`RemoveDir`, `RemoveDirIfExist` and `ClearDir` delete recursively.

| Method             | Signature                                                               | Description                                              |
| ------------------ | ----------------------------------------------------------------------- | -------------------------------------------------------- |
| `CreateDir`        | `(path string) (bool, *wrapper)`                                        | Create with parents, mode 0755                           |
| `CreateDirs`       | `(perm fs.FileMode, paths ...string) (bool, *wrapper)`                  | Create each path with `perm`; empty paths are skipped    |
| `CreateSubDirs`    | `(perm fs.FileMode, parent string, subdirs ...string) (bool, *wrapper)` | Create under `parent`; names are not confined to it      |
| `RemoveDir`        | `(path string) (bool, *wrapper)`                                        | Delete the path and everything in it; missing is success |
| `RemoveDirIfExist` | `(path string) (bool, *wrapper)`                                        | Delete only a directory; a file is left alone            |
| `ClearDir`         | `(path string) (bool, *wrapper)`                                        | Delete the contents, keep the directory                  |
| `ListDir`          | `(path string) ([]string, *wrapper)`                                    | All names, sorted                                        |
| `ListDirFiles`     | `(path string) ([]string, *wrapper)`                                    | Regular files, without symbolic links                    |
| `ListDirDirs`      | `(path string) ([]string, *wrapper)`                                    | Subdirectories, without symbolic links                   |

### Paths

No file system access except `AbsPath`, `HomeDir` and `WorkingDir`, which ask the operating system.

| Method          | Signature                             | Description                                                      |
| --------------- | ------------------------------------- | ---------------------------------------------------------------- |
| `BaseName`      | `(path string) (string, *wrapper)`    | Last element; `.` for an empty path                              |
| `DirName`       | `(path string) (string, *wrapper)`    | All but the last element; `.` for an empty path                  |
| `Ext`           | `(path string) (string, *wrapper)`    | Extension with dot; 400 if none                                  |
| `Extname`       | `(path string) (string, *wrapper)`    | Extension without dot; 400 if none                               |
| `JoinPath`      | `(elem ...string) (string, *wrapper)` | Join and clean; 400 if nothing to join                           |
| `CleanPath`     | `(path string) (string, *wrapper)`    | Lexical clean; does not confine                                  |
| `IsAbsPath`     | `(path string) (bool, *wrapper)`      | `false` (400) for a relative path                                |
| `PathNoExt`     | `(path string) (string, *wrapper)`    | Path without extension; 400 if nothing is left, as for `.bashrc` |
| `NameNoExt`     | `(path string) (string, *wrapper)`    | File name without extension; 400 for an empty path               |
| `SplitPath`     | `(path string) (PathSplit, *wrapper)` | Directory and file; 400 for an empty path                        |
| `AbsPath`       | `(path string) (string, *wrapper)`    | Absolute, cleaned; links not resolved                            |
| `HomeDir`       | `() (string, *wrapper)`               | Home directory of the current user                               |
| `WorkingDir`    | `() (string, *wrapper)`               | Working directory                                                |
| `TempDir`       | `() (string, *wrapper)`               | System temporary directory; not checked for existence            |
| `HumanizeBytes` | `(size int64) (string, *wrapper)`     | `1.5 KiB` form; a negative size is `0 B` with 400                |
| `MimeFromName`  | `(name string) (string, *wrapper)`    | Media type by extension, else `MimeOctetStream`                  |

### Temporary files

`Close` removes the file. New files have mode 0600.

| Method            | Signature                                     | Description                                                |
| ----------------- | --------------------------------------------- | ---------------------------------------------------------- |
| `NewTempFile`     | `() (*TempFile, *wrapper)`                    | In the system temporary directory                          |
| `NewTempFileAt`   | `(dir, pattern string) (*TempFile, *wrapper)` | In `dir`, named after `pattern`; empty selects the default |
| `NewTempFilename` | `(pattern string) (*TempFile, *wrapper)`      | Named after `pattern`                                      |
| `TempFileStat`    | `(t *TempFile) (os.FileInfo, *wrapper)`       | `FileInfo`; a nil file fails with `ErrNilResource`         |

### Resources

A `From` method replaces the content without closing the previous one. A nil resource fails with `ErrNilResource`.

| Method                 | Signature                                                          | Description                                                          |
| ---------------------- | ------------------------------------------------------------------ | -------------------------------------------------------------------- |
| `NewMemBlob`           | `(data []byte) (*MemBlob, *wrapper)`                               | Wrap a slice without copying it                                      |
| `NewResource`          | `() (*Resource, *wrapper)`                                         | Empty resource; `Close` it                                           |
| `ResourceFromFile`     | `(r *Resource, f *os.File) (*Resource, *wrapper)`                  | Adopt an open file; `Close` keeps it on disk                         |
| `ResourceFromPath`     | `(r *Resource, path string, autoClose bool) (*Resource, *wrapper)` | Open and adopt. With `autoClose` true the content **cannot** be read |
| `ResourceFromReader`   | `(r *Resource, src io.Reader) (*Resource, *wrapper)`               | Read `src`, spilling to disk above the threshold                     |
| `ResourceFromTempFile` | `(r *Resource, write func(io.Writer) error) (*Resource, *wrapper)` | Fill a temporary file with `write`                                   |
| `ResourceRewind`       | `(r *Resource) (bool, *wrapper)`                                   | Seek to the start                                                    |
| `ResourceCopyTo`       | `(r *Resource, dst io.Writer) (int64, *wrapper)`                   | Copy from the **current** position                                   |
| `ResourceDrain`        | `(r *Resource) (int64, *wrapper)`                                  | `ResourceCopyTo`, discarding                                         |
| `ResourceReadAll`      | `(r *Resource) (string, *wrapper)`                                 | Rewind and return everything, in memory                              |
| `ResourceReadAllBytes` | `(r *Resource) ([]byte, *wrapper)`                                 | The same, as bytes                                                   |

## Types, constants and variables

| Symbol                                                                                                                   | Description                                                    |
| ------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------- |
| `FileSystem`, `FS`                                                                                                       | The namespace and its value                                    |
| `PathSplit{Dir, File}`                                                                                                   | Result of `SplitPath`                                          |
| `TempFile`, `Resource`, `SafeFileWriter`, `MemBlob`, `ReadSeekCloser`, `FileOpenFlags`                                   | Aliases of the `sysx` types; their other methods are unchanged |
| `CWA`, `CWT`, `CW`, `AW`, `TW`, `RO`, `RW`, `CRW`, `CRWT`, `ARW`, `TARW`, `TRW`, `CRWA`                                  | Open flags; `FileOpenFlags.String` spells each one out         |
| `MimeOctetStream`, `MimeText`, `MimeCSV`, `MimeJSON`, `MimeXML`, `MimeHTML`, `MimePDF`, `MimeZIP`, `MimeGZIP`, `MimeSQL` | Media types                                                    |
| `DefaultSpillThreshold`                                                                                                  | Bytes `ResourceFromReader` keeps in memory (8 MiB)             |
| `ErrNilResource`                                                                                                         | A nil file-backed value or a missing argument                  |

## Permissions

The umask applies unless noted.

| Method                                                                                   | New file or directory                                             |
| ---------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `WriteBytes`, `WriteString`, `WriteBytesWithLocked`, `Append*`, `SafeFileWriter` appends | 0644                                                              |
| `AtomicWriteBytes`, `SafeWriterOverwrite`                                                | exactly 0644, ignoring the umask; an existing file keeps its mode |
| `WriteLines`, `Touch`                                                                    | 0666                                                              |
| `NewTempFile*`                                                                           | 0600                                                              |
| `CopyFile`                                                                               | the mode of `src`                                                 |
| `CreateDir`                                                                              | 0755                                                              |
| `OpenFile`, `AtomicOpenFile`, `CreateDirs`, `CreateSubDirs`                              | the `perm` you pass                                               |

## Concurrency and locking

- `WriteBytesWithLocked` and `AtomicOpenFile` share one in-process lock per path. `AppendOrWriteBytes` and `AppendOrCopyFrom` share another.
- The `AtomicOpenFile` file lock is advisory on Unix and enforced by Windows.
- While one `AtomicOpenFile` call waits for the file lock, others for the same path wait too.
- Calling `AtomicOpenFile` again for a file you hold with a write lock **deadlocks**.
