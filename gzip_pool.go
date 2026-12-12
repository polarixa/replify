package replify

import (
	"compress/gzip"
	"io"
	"sync"
)

// A gzip.Writer holds large compression state (hundreds of KiB), so creating one per response is slow and
// produces heavy garbage. Writers are pooled per level, because Reset keeps the level.
//
// Safety:
//   - A writer is returned only after a clean Close, and is first Reset to io.Discard, so an idle pooled
//     writer never references a finished http.ResponseWriter.
//   - Reset clears all compression history, so no data of a previous response can reach the next one.
//   - A writer whose Close failed is dropped and left to the GC.

// gzipPools holds one pool per valid level: HuffmanOnly (-2), DefaultCompression (-1) and 0 to 9.
var gzipPools [gzip.BestCompression + 3]sync.Pool

// validGzipLevel reports whether level is accepted by [gzip.NewWriterLevel].
func validGzipLevel(level int) bool {
	return level >= gzip.HuffmanOnly && level <= gzip.BestCompression
}

// acquireGzip returns a gzip writer for level that writes to dst. The level must be valid.
func acquireGzip(level int, dst io.Writer) *gzip.Writer {
	if zw, ok := gzipPools[level-gzip.HuffmanOnly].Get().(*gzip.Writer); ok {
		zw.Reset(dst)
		return zw
	}
	zw, _ := gzip.NewWriterLevel(dst, level) // level is validated by the builder, so no error
	return zw
}

// releaseGzip gives zw back after a successful Close.
// It resets the writer to [io.Discard] so that it does not hold a reference to the previous destination.
func releaseGzip(level int, zw *gzip.Writer) {
	zw.Reset(io.Discard)
	gzipPools[level-gzip.HuffmanOnly].Put(zw)
}
