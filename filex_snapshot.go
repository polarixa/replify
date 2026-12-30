package replify

import (
	"encoding/json"

	"github.com/polarixa/replify/pkg/sysx"
)

// The snapshot types of package sysx.
type (
	FileFacts = sysx.FileFacts
	Manifest  = sysx.Manifest
	Delta     = sysx.Delta
)

// SnapshotDir describes the regular files below dir, as sysx.SnapshotDir does.
// The manifest is held in memory. It returns nil on failure.
func (FileSystem) SnapshotDir(dir string) (Manifest, *wrapper) {
	v, err := sysx.SnapshotDir(dir)
	return v, fsAck("SnapshotDir", err)
}

// DiffSnapshots compares the older manifest a with the newer manifest b by
// content, as sysx.DiffManifests does. It always succeeds, also when nothing
// differs.
func (FileSystem) DiffSnapshots(a, b Manifest) (Delta, *wrapper) {
	return sysx.DiffManifests(a, b), fsOK()
}

// SnapshotResource returns the manifest of dir as an in-memory JSON
// [Resource] named "snapshot.json". The JSON holds the relative file names.
// Bytes of a name that are not valid UTF-8 are replaced, so take
// [FileSystem.SnapshotDir] if such names matter. It returns nil on failure.
func (FileSystem) SnapshotResource(dir string) (*Resource, *wrapper) {
	manifest, err := sysx.SnapshotDir(dir)
	if err != nil {
		return nil, fsFail("SnapshotResource", err)
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		return nil, fsFail("SnapshotResource", err)
	}
	return sysx.NewResource().WithName("snapshot.json").FromBytes(data), fsOK()
}
