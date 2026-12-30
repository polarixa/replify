package releaseapi

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
)

// maxSite bounds the unpacked size of a release.
const maxSite = 1 << 20

// validVersion also keeps a version from being a path or a hidden name.
var validVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// FileService keeps releases in <root>/releases/<version> and serves the one
// that <root>/current points to.
type FileService struct {
	root, releases, current string

	mu      sync.Mutex // makes checks and the changes that follow one step
	history []string   // activated versions, the current one last
}

var _ Service = (*FileService)(nil)

// NewFileService creates the directories below root.
func NewFileService(root string) (*FileService, error) {
	s := &FileService{
		root:     root,
		releases: filepath.Join(root, "releases"),
		current:  filepath.Join(root, "current"),
	}
	return s, exutil.Done(replify.FS.CreateDir(s.releases))
}

// ReleasesDir holds the releases, and the staging directories while publishing.
func (s *FileService) ReleasesDir() string { return s.releases }

// Publish unpacks the archive in a staging directory and renames it into place
// only when all of it is there. Whatever fails, staging is removed.
func (s *FileService) Publish(ctx context.Context, version string, archive io.Reader) (Release, error) {
	if !validVersion.MatchString(version) {
		return Release{}, &Error{http.StatusBadRequest, "invalid version"}
	}
	err := exutil.Done(replify.FS.WithStaging(s.releases, func(staging string) error {
		upload := filepath.Join(staging, "upload.zip")
		if err := save(upload, archive); err != nil {
			return err
		}
		site := filepath.Join(staging, "site")
		if err := exutil.Done(replify.FS.Unzip(upload, site, maxSite)); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		s.mu.Lock()
		defer s.mu.Unlock()
		if exists, _ := replify.FS.DirExists(s.path(version)); exists {
			return &Error{http.StatusConflict, "release already exists"}
		}
		return exutil.Done(replify.FS.Move(site, s.path(version)))
	}))
	if err != nil {
		return Release{}, err
	}
	return Release{Version: version}, nil
}

// List returns the releases by name. Staging directories are hidden names.
func (s *FileService) List(context.Context) ([]Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, err := exutil.Value(replify.FS.ListDirDirs(s.releases))
	if err != nil {
		return nil, err
	}
	current, err := s.active()
	if err != nil {
		return nil, err
	}
	list := []Release{}
	for _, name := range names {
		if !strings.HasPrefix(name, ".") {
			list = append(list, Release{Version: name, Active: name == current})
		}
	}
	return list, nil
}

// Activate points current at a release.
func (s *FileService) Activate(ctx context.Context, version, expect string) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.active()
	if err != nil {
		return Deployment{}, err
	}
	if expect != "" && expect != current {
		return Deployment{}, &Error{http.StatusPreconditionFailed, "current release is " + current}
	}
	if err := s.swap(ctx, version); err != nil {
		return Deployment{}, err
	}
	if version != current {
		s.history = append(s.history, version)
	}
	return s.deployment(), nil
}

// Rollback drops the current version from the history.
func (s *FileService) Rollback(ctx context.Context) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.history) < 2 {
		return Deployment{}, &Error{http.StatusConflict, "there is no earlier release"}
	}
	if err := s.swap(ctx, s.history[len(s.history)-2]); err != nil {
		return Deployment{}, err
	}
	s.history = s.history[:len(s.history)-1]
	return s.deployment(), nil
}

// Delete removes a release from disk and from the history.
func (s *FileService) Delete(_ context.Context, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.find(version); err != nil {
		return err
	}
	current, err := s.active()
	if err != nil {
		return err
	}
	if version == current {
		return &Error{http.StatusConflict, "release is being served"}
	}
	kept := s.history[:0]
	for _, v := range s.history {
		if v != version {
			kept = append(kept, v)
		}
	}
	s.history = kept
	return exutil.Done(replify.FS.RemoveDir(s.path(version)))
}

// File resolves the current release once, so that it is read from one release
// even if another is activated meanwhile.
func (s *FileService) File(_ context.Context, version, name string) (data []byte, err error) {
	if version == "" {
		if version, err = s.active(); err != nil {
			return nil, err
		}
		if version == "" {
			return nil, ErrNotDeployed
		}
	}
	if err := s.find(version); err != nil {
		return nil, err
	}
	root, err := exutil.Value(replify.FS.OpenRoot(s.path(version)))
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

func (s *FileService) path(version string) string { return filepath.Join(s.releases, version) }

// find reports whether a release exists.
func (s *FileService) find(version string) error {
	if !validVersion.MatchString(version) {
		return ErrNoRelease
	}
	if exists, _ := replify.FS.DirExists(s.path(version)); !exists {
		return ErrNoRelease
	}
	return nil
}

// active reads the current link. It is "" before the first activation.
func (s *FileService) active() (string, error) {
	target, res := replify.FS.ReadLink(s.current)
	switch {
	case res.StatusCode() == http.StatusNotFound:
		return "", nil
	case res.IsError():
		return "", res
	}
	return filepath.Base(target), nil
}

// swap retargets current. The target is relative, so root can be moved.
func (s *FileService) swap(ctx context.Context, version string) error {
	if err := s.find(version); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return exutil.Done(replify.FS.SwapSymlink(s.current, filepath.Join("releases", version)))
}

// deployment describes the history. The caller holds s.mu.
func (s *FileService) deployment() Deployment {
	n := len(s.history)
	d := Deployment{Current: s.history[n-1]}
	if n > 1 {
		d.Previous = s.history[n-2]
	}
	return d
}

// save streams r into a new file.
func save(path string, r io.Reader) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	_, err = io.Copy(f, r)
	return err
}
