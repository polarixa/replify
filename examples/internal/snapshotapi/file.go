package snapshotapi

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
)

// keep is how many snapshots of a project stay in memory.
const keep = 20

// FileService takes snapshots of configured directories.
type FileService struct {
	projects map[string]string // name to directory

	mu      sync.Mutex
	next    int
	history map[string][]Snapshot
}

var _ Service = (*FileService)(nil)

// NewFileService serves the directories of projects, keyed by project name.
func NewFileService(projects map[string]string) *FileService {
	return &FileService{projects: projects, history: make(map[string][]Snapshot)}
}

// Create walks the project and stores what it finds.
func (s *FileService) Create(ctx context.Context, project string) (Info, error) {
	manifest, err := s.live(ctx, project)
	if err != nil {
		return Info{}, err
	}
	info := Info{Files: len(manifest), CreatedAt: time.Now().UTC()}
	for _, file := range manifest {
		info.Bytes += file.Size
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	info.ID = "s" + strconv.Itoa(s.next)
	all := append(s.history[project], Snapshot{Info: info, Manifest: manifest})
	s.history[project] = all[max(0, len(all)-keep):]
	return info, nil
}

// List returns what is stored for the project.
func (s *FileService) List(_ context.Context, project string) ([]Info, error) {
	if _, ok := s.projects[project]; !ok {
		return nil, ErrNoProject
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []Info{}
	for _, snapshot := range s.history[project] {
		list = append(list, snapshot.Info)
	}
	return list, nil
}

// Get returns one stored snapshot. Its manifest must not be modified.
func (s *FileService) Get(_ context.Context, project, id string) (Snapshot, error) {
	if _, ok := s.projects[project]; !ok {
		return Snapshot{}, ErrNoProject
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.history[project]
	if i := slices.IndexFunc(all, func(v Snapshot) bool { return v.ID == id }); i >= 0 {
		return all[i], nil
	}
	return Snapshot{}, ErrNoSnapshot
}

// Diff compares by content.
func (s *FileService) Diff(ctx context.Context, project, from, to string) (replify.Delta, error) {
	older, err := s.Get(ctx, project, from)
	if err != nil {
		return replify.Delta{}, err
	}
	var newer replify.Manifest
	if to == "" {
		newer, err = s.live(ctx, project)
	} else {
		var snapshot Snapshot
		snapshot, err = s.Get(ctx, project, to)
		newer = snapshot.Manifest
	}
	if err != nil {
		return replify.Delta{}, err
	}
	return exutil.Value(replify.FS.DiffSnapshots(older.Manifest, newer))
}

// Export builds snapshot.json from the current files.
func (s *FileService) Export(ctx context.Context, project string) (*replify.Resource, error) {
	dir, err := s.dir(ctx, project)
	if err != nil {
		return nil, err
	}
	return exutil.Value(replify.FS.SnapshotResource(dir))
}

// ReadFile reads through a RootFS, so that neither the name nor a symbolic
// link in the project can reach a file outside it.
func (s *FileService) ReadFile(ctx context.Context, project, name string) (data []byte, err error) {
	dir, err := s.dir(ctx, project)
	if err != nil {
		return nil, err
	}
	root, err := exutil.Value(replify.FS.OpenRoot(dir))
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := exutil.Done(root.Close()); err == nil {
			err = cerr
		}
	}()
	return exutil.Value(root.ReadFile(name))
}

// dir finds the directory of a project.
func (s *FileService) dir(ctx context.Context, project string) (string, error) {
	dir, ok := s.projects[project]
	if !ok {
		return "", ErrNoProject
	}
	// The snapshot calls take no context: check before starting one.
	return dir, ctx.Err()
}

// live is the manifest of the files as they are now.
func (s *FileService) live(ctx context.Context, project string) (replify.Manifest, error) {
	dir, err := s.dir(ctx, project)
	if err != nil {
		return nil, err
	}
	return exutil.Value(replify.FS.SnapshotDir(dir))
}
