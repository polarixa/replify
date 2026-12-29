package uploadapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
)

// Limits bounds what clients can make the server store. The library has no
// limits of its own.
type Limits struct {
	ChunkSize int   // bytes in every chunk but the last
	MaxSize   int64 // bytes in one file
}

// FileService keeps chunks in <root>/chunks and finished files in <root>/files.
type FileService struct {
	chunks, files string
	limits        Limits

	mu      sync.Mutex
	uploads map[string]*upload
}

type upload struct {
	// Chunk saves share the lock; Complete and Abort take it alone, because
	// MergeChunks must not run while a chunk of the same upload is saved.
	mu      sync.RWMutex
	spec    Spec
	total   int
	result  *Result // set once completed
	aborted bool
}

var _ Service = (*FileService)(nil)

// NewFileService creates the directories below root.
func NewFileService(root string, limits Limits) (*FileService, error) {
	s := &FileService{
		chunks:  filepath.Join(root, "chunks"),
		files:   filepath.Join(root, "files"),
		limits:  limits,
		uploads: make(map[string]*upload),
	}
	for _, dir := range []string{s.chunks, s.files} {
		if err := exutil.Done(replify.FS.CreateDir(dir)); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// ChunkDir is the directory to pass to CleanupOldFiles.
func (s *FileService) ChunkDir() string { return s.chunks }

// Path is where the finished file of an upload is stored.
func (s *FileService) Path(id string) string { return filepath.Join(s.files, id) }

// Create registers an upload under a random ID chosen by the server.
func (s *FileService) Create(_ context.Context, spec Spec) (Upload, error) {
	if spec.Size <= 0 || spec.Filename == "" || len(spec.SHA256) != 2*sha256.Size {
		return Upload{}, &Error{http.StatusBadRequest, "filename, size and sha256 are required"}
	}
	if spec.Size > s.limits.MaxSize {
		return Upload{}, &Error{http.StatusRequestEntityTooLarge, "file is too large"}
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Upload{}, err
	}
	id := hex.EncodeToString(random[:])
	size := int64(s.limits.ChunkSize)
	u := &upload{spec: spec, total: int((spec.Size + size - 1) / size)}

	s.mu.Lock()
	s.uploads[id] = u
	s.mu.Unlock()
	return s.view(id, u)
}

// PutChunk checks the chunk against what was declared and stores it.
func (s *FileService) PutChunk(ctx context.Context, id string, index int, data []byte, digest string) error {
	u, err := s.find(id)
	if err != nil {
		return err
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	switch {
	case u.aborted:
		return ErrNotFound
	case u.result != nil:
		return &Error{http.StatusConflict, "upload is already completed"}
	case index < 0 || index >= u.total:
		return &Error{http.StatusBadRequest, "chunk index is out of range"}
	}
	want := s.limits.ChunkSize
	if index == u.total-1 {
		want = int(u.spec.Size - int64(index)*int64(s.limits.ChunkSize))
	}
	if len(data) != want {
		return &Error{http.StatusBadRequest, "chunk must have " + strconv.Itoa(want) + " bytes"}
	}
	if sum := sha256.Sum256(data); digest != "" && !strings.EqualFold(digest, hex.EncodeToString(sum[:])) {
		return ErrChecksum // damaged on the way: the client can send it again
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return exutil.Done(replify.FS.SaveChunk(s.chunks, id, index, data))
}

// Status tells a client which chunks it still has to send.
func (s *FileService) Status(_ context.Context, id string) (Upload, error) {
	u, err := s.find(id)
	if err != nil {
		return Upload{}, err
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return s.view(id, u)
}

// Complete merges the chunks and checks the hash of the whole file.
func (s *FileService) Complete(_ context.Context, id string) (Result, error) {
	u, err := s.find(id)
	if err != nil {
		return Result{}, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.aborted {
		return Result{}, ErrNotFound
	}
	if u.result != nil {
		return *u.result, nil // a retried request
	}
	dst := s.Path(id)
	// total comes from the server's record, never from the request.
	if err := exutil.Done(replify.FS.MergeChunks(s.chunks, id, dst, u.total)); err != nil {
		return Result{}, err
	}
	ok, res := replify.FS.VerifyFile(dst, u.spec.SHA256)
	if !ok {
		// The chunks are gone, so the client has to send them all again.
		if err := exutil.Done(replify.FS.RemoveFileIfExist(dst)); err != nil {
			return Result{}, err
		}
		if res.StatusCode() == http.StatusBadRequest {
			return Result{}, ErrChecksum
		}
		return Result{}, res
	}
	u.result = &Result{ID: id, Filename: u.spec.Filename, Size: u.spec.Size, SHA256: u.spec.SHA256}
	return *u.result, nil
}

// Abort forgets an unfinished upload and deletes its chunks.
func (s *FileService) Abort(_ context.Context, id string) error {
	u, err := s.find(id)
	if err != nil {
		return err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.aborted {
		return ErrNotFound
	}
	if u.result != nil {
		return &Error{http.StatusConflict, "upload is already completed"}
	}
	if err := exutil.Done(replify.FS.RemoveDirIfExist(filepath.Join(s.chunks, id))); err != nil {
		return err
	}
	u.aborted = true
	s.mu.Lock()
	delete(s.uploads, id)
	s.mu.Unlock()
	return nil
}

// find looks an ID up. Only IDs made by Create reach the file system.
func (s *FileService) find(id string) (*upload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.uploads[id]; ok {
		return u, nil
	}
	return nil, ErrNotFound
}

// view reads which chunks are on disk. The caller holds u.mu, or owns u.
func (s *FileService) view(id string, u *upload) (Upload, error) {
	v := Upload{ID: id, ChunkSize: s.limits.ChunkSize, Total: u.total, Missing: []int{}, Completed: u.result != nil}
	for i := 0; i < u.total && !v.Completed; i++ {
		found, res := replify.FS.FileExists(filepath.Join(s.chunks, id, strconv.Itoa(i)+".part"))
		if res.IsError() && res.StatusCode() != http.StatusNotFound {
			return Upload{}, res
		}
		if !found {
			v.Missing = append(v.Missing, i)
		}
	}
	return v, nil
}
