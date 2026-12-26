# Design: file system API (`replify.FS`)

|               |                                                                                                      |
| ------------- | ---------------------------------------------------------------------------------------------------- |
| **Status**    | Accepted; implemented, not yet released (CHANGELOG `[Unreleased]`)                                   |
| **Date**      | 2026-12-26                                                                                           |
| **Version**   | Document v1.0, describes the code after `960bba0`                                                    |
| **Audience**  | Maintainers of `filex*.go` and `pkg/sysx`                                                            |
| **Review**    | Not yet peer reviewed                                                                                |
| **Reference** | [API reference](../api/filex.md) · source `filex.go`, `filex_errors*.go` · `examples/68_*` to `82_*` |

## 1. Problem

`pkg/sysx` returns plain Go errors. A service that touches files has to map each one to an HTTP status and a reason code, and has to keep file system paths, which are part of the error text, out of what it sends to clients. `replify.FS` does both once.

## 2. Decisions

| #   | Decision                                                                                           | Reason                                                                                                                |
| --- | -------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| D1  | Operations are methods of a stateless `FileSystem` value, `replify.FS`, that delegate to `sysx`.   | One namespace and one behaviour; no second implementation to keep in step.                                            |
| D2  | Methods return `(T, *wrapper)`, not `(T, *R)`.                                                     | The response can be chained and written directly; `ReplyPtr()` gives the `*R` where needed.                           |
| D3  | The response is never nil, and each call gets its own.                                             | Callers may keep and modify it, so it is neither shared nor pooled.                                                   |
| D4  | Responses are built with `New()`, successful ones included.                                        | Consistency with the rest of the library (request ID, timestamp). A leaner constructor was tried and dropped; see §5. |
| D5  | One classifier, `classifyFS`, maps errors with `errors.Is`, never by matching text.                | One place to read and test; wrapped errors are recognized on every platform.                                          |
| D6  | Serialized responses carry fixed text only. The issue is set explicitly.                           | Error text holds paths, and the automatic issue would copy it.                                                        |
| D7  | The wrapper has `Unwrap`, so `errors.Is` and `errors.As` work on a response.                       | Server code needs the original error although clients must not see it.                                                |
| D8  | A `false` predicate, or an empty derived value where that is not meaningful, is a failed response. | The status says why: missing, forbidden, wrong kind of entry or not empty.                                            |
| D9  | Permissions are never widened and a permission error is never retried.                             | A library must not work around the access rules of its host.                                                          |
| D10 | Paths are not confined to a base directory.                                                        | The API mirrors `os` and `sysx`; confinement is the caller's job (`filepath.IsLocal`, `os.Root`).                     |
| D11 | Processes, commands, network, environment, runtime and `Must*` functions are not exposed.          | Outside the scope of a file system API.                                                                               |
| D12 | No new dependencies.                                                                               | The module stays as it was.                                                                                           |

## 3. Design

### 3.1 Call flow

```mermaid
flowchart TD
    A[replify.FS method] --> B[sysx function]
    B --> C{error?}
    C -- no --> D["fsOK: 200"]
    C -- yes --> E[classifyFS]
    E --> F["fsFail: status, reason, fixed message"]
    F --> G["original error kept for errors.Is / As"]
```

| Helper    | Used by                                                |
| --------- | ------------------------------------------------------ |
| `fsAck`   | Methods that return a value                            |
| `fsAckb`  | Methods that only return an error; adds the `bool`     |
| `fsCheck` | Predicates                                             |
| `fsValue` | `Ext`, `Extname`, `JoinPath`, `PathNoExt`, `NameNoExt` |

### 3.2 Predicates

`sysx` predicates answer with a bare `bool`, so the reason for `false` is found by a second lookup:

```mermaid
flowchart TD
    A[predicate] --> B{answer}
    B -- true --> C["200, no lookup"]
    B -- false --> D{"stat the path (Lstat for IsSymlink)"}
    D -- fails --> E["report that error: 404, 403, ..."]
    D -- succeeds --> F["report the cause of the predicate: 400, 403, 404, 409"]
```

`IsWritable` opens the file itself to keep the error. `IsBinary`, `IsDirEmpty` and `IsSafeDirEmpty` use the error that `sysx` returns. `IsAbsPath` does not touch the file system.

### 3.3 Classification order

The first match wins. "Directory not empty" is tested before `fs.ErrExist`, because that error matches both. Platform errors are recognized by predicates in `filex_errors_unix.go` and `filex_errors_windows.go`. The full table is in the [API reference](../api/filex.md#errors).

## 4. Consequences

- Callers test `w.IsError()`. `w != nil` is always true.
- A plain "no", such as `IsBinary` on a text file, is a failed response. Code that logs or alerts on every failure will see it.
- The `false` path of a predicate costs a second lookup, and the file can change between the two. The status then reflects the later state.
- `w.Cause()` and `w.Error()` return only the root cause. The path needs `errors.As` with `*fs.PathError` or `*os.LinkError`.
- External packages cannot name `*wrapper`. They use it through type inference or an interface of their own.

## 5. Measurements

Apple M2, Go 1.24.0, darwin/arm64, one run of `filex_bench_test.go` on 2026-12-26. `direct` calls `sysx`, `wrapped` calls `replify.FS`.

| Operation         | direct                     | wrapped                      |
| ----------------- | -------------------------- | ---------------------------- |
| `BaseName`        | 5.5 ns, 0 allocs           | 176 ns, 488 B, 4 allocs      |
| `FileExists`      | 1,459 ns, 304 B, 2 allocs  | 1,752 ns, 792 B, 6 allocs    |
| `ReadBytes` small | 15,047 ns, 920 B, 5 allocs | 13,783 ns, 1,408 B, 9 allocs |
| `ReadBytes` 8 MiB | 1,120,750 ns, 6 allocs     | 1,121,547 ns, 10 allocs      |
| Failure           | not measured               | 2,826 ns, 1,400 B, 32 allocs |

The response costs about 4 allocations and 490 bytes. That is lost in file I/O and dominates a path helper: in a hot loop, use `path/filepath`. With the leaner constructor, `BaseName` measured about 37 ns and 1 allocation.

## 6. Known gaps

Behaviour of the current code, recorded and not fixed:

| Gap                                                                                               | Effect                                                             |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `ResourceFromPath(r, path, true)` closes the file before returning.                               | The content cannot be read.                                        |
| `Tail(path, n)` with `n <= 0` does not open the file.                                             | A missing file is reported as success.                             |
| `ReadLines`, `Head` and `StreamLines` stop at a line over 64 KiB.                                 | Status 500.                                                        |
| An error returned by a `StreamLines` handler or a resource producer is classified like any other. | Usually status 500, although the file system did not fail.         |
| `IsReadable` and `IsExecutable` test only the owner's permission bit on Unix.                     | The answer can differ from what the process is allowed to do.      |
| `AtomicOpenFile` waits for the file lock while holding the in-process lock for the path.          | A second call for a file already held with a write lock deadlocks. |
