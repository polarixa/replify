package replify

import "github.com/polarixa/replify/pkg/sysx"

// ErrChunksIncomplete is matched by the response of [FileSystem.MergeChunks]
// when chunks are missing.
var ErrChunksIncomplete = sysx.ErrChunksIncomplete

// SaveChunk stores one chunk of an upload, as sysx.SaveChunk does. uploadID
// must be a single path element; a bad one or a negative index fails with 400.
// Calls for different indices may run at the same time. Sizes and counts are
// not limited.
//
// Reclaim abandoned uploads with [FileSystem.CleanupOldFiles](dir, "*.part",
// maxAge).
func (FileSystem) SaveChunk(dir, uploadID string, index int, data []byte) (bool, *wrapper) {
	return fsAckb("SaveChunk", sysx.SaveChunk(dir, uploadID, index, data))
}

// MergeChunks joins the chunks 0 to total-1 into dst and DELETES the upload
// directory, as sysx.MergeChunks does. Missing chunks fail with 409 and
// [ErrChunksIncomplete], leaving dst and the chunks as they were. The response
// does not name them: server code gets the list from the Err of the
// *fs.PathError found with errors.As. A bad argument fails with 400.
func (FileSystem) MergeChunks(dir, uploadID, dst string, total int) (bool, *wrapper) {
	return fsAckb("MergeChunks", sysx.MergeChunks(dir, uploadID, dst, total))
}
