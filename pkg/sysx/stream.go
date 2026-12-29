package sysx

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// progressChunk is the number of bytes between progress reports.
const progressChunk = 32 << 10

// CopyFileContext is [CopyFile] that stops when ctx is done. ctx is checked
// before dst is touched and before each chunk is read. A read or write that is
// blocked, for example on a named pipe, is not interrupted.
//
// On cancellation it returns ctx.Err() and dst can be left PARTLY WRITTEN or
// empty, its previous content lost. Remove it, or copy to a temporary file and
// rename, if that matters.
//
// Parameters:
//   - `ctx`: bounds the copy; it must not be nil.
//   - `src`: the file to copy.
//   - `dst`: the file to create or replace.
//
// Returns:
//
// nil on success, ctx.Err() if ctx is done, otherwise the error of the copy.
func CopyFileContext(ctx context.Context, src, dst string) error {
	if err := checkContext(ctx, "CopyFileContext"); err != nil {
		return err
	}
	return copyFileWith(src, dst, 0, contextCopy(ctx))
}

// CopyDirContext is [CopyDir] that stops when ctx is done. ctx is checked
// before each directory, entry and chunk.
//
// On cancellation it returns ctx.Err() and leaves a PARTIAL tree: the entries
// already copied stay, and one file can be partly written.
//
// Parameters:
//   - `ctx`: bounds the copy; it must not be nil.
//   - `src`: the directory to copy.
//   - `dst`: the destination directory.
//
// Returns:
//
// nil on success, ctx.Err() if ctx is done, otherwise the error of the copy.
func CopyDirContext(ctx context.Context, src, dst string) error {
	if err := checkContext(ctx, "CopyDirContext"); err != nil {
		return err
	}
	return copyDir(ctx, src, dst, false)
}

// StreamLinesContext is [StreamLines] that stops when ctx is done. ctx is
// checked before the file is opened and before each call of handler. A blocked
// read is not interrupted, and a running handler must watch ctx itself.
//
// On cancellation it returns ctx.Err(); the lines already passed to handler
// have been processed, so the work can be PARTIAL.
//
// Parameters:
//   - `ctx`:     bounds the reading; it must not be nil.
//   - `path`:    the file to read.
//   - `handler`: called for each line; it must not be nil.
//
// Returns:
//
// nil on success, ctx.Err() if ctx is done, otherwise the first error of
// handler or of reading.
func StreamLinesContext(ctx context.Context, path string, handler func(string) error) error {
	if err := checkContext(ctx, "StreamLinesContext"); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := handler(scanner.Text()); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return scanner.Err()
}

// CopyFileProgress is [CopyFile] that reports progress. fn is called with the
// number of bytes copied and the size of src after each chunk of 32 KiB, and
// once more when the copy has succeeded, then with done equal to total. done
// never decreases. total is the size when src was opened, raised to done if
// the file grows, and equal to done in the final call.
//
// fn runs on the goroutine of the caller and stops the copy while it runs, so
// it must be fast: do not block on a channel or the network in it. A nil fn
// makes this a plain [CopyFile].
//
// A failed copy can leave dst partly written, and fn gets no final call.
//
// Parameters:
//   - `src`: the file to copy.
//   - `dst`: the file to create or replace.
//   - `fn`:  receives the progress; may be nil.
//
// Returns:
//
// nil on success, otherwise the error of the copy.
func CopyFileProgress(src, dst string, fn func(done, total int64)) error {
	if fn == nil {
		return CopyFile(src, dst)
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	// The size of a pipe or device says nothing about its content.
	if !info.Mode().IsRegular() {
		return &fs.PathError{Op: "copy", Path: src, Err: fs.ErrInvalid}
	}
	total := info.Size()
	var done int64
	err = copyFileWith(src, dst, 0, func(out io.Writer, in io.Reader) (int64, error) {
		buf := make([]byte, progressChunk)
		for {
			n, err := io.ReadFull(in, buf)
			if n > 0 {
				if _, werr := out.Write(buf[:n]); werr != nil {
					return done, werr
				}
				done += int64(n)
				fn(done, max(total, done))
			}
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return done, nil
			}
			if err != nil {
				return done, err
			}
		}
	})
	if err != nil {
		return err
	}
	fn(done, done)
	return nil
}

// checkContext fails if ctx is nil or already done.
func checkContext(ctx context.Context, op string) error {
	if ctx == nil {
		return fmt.Errorf("sysx: %s: nil context: %w", op, fs.ErrInvalid)
	}
	return ctx.Err()
}

// contextCopy returns io.Copy that stops with ctx.Err() before the next chunk
// once ctx is done.
func contextCopy(ctx context.Context) transferFunc {
	// A context that cannot be cancelled keeps the fast paths of io.Copy.
	if ctx.Done() == nil {
		return io.Copy
	}
	return func(out io.Writer, in io.Reader) (int64, error) {
		return io.Copy(out, contextReader{ctx, in})
	}
}

// contextReader reads from r until ctx is done.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

// Read implements io.Reader.
func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
