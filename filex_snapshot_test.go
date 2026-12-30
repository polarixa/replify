package replify

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/polarixa/replify/pkg/fj"
)

func TestFS_Snapshot(t *testing.T) {
	d := t.TempDir()
	if err := os.Mkdir(filepath.Join(d, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "sub", "b.txt"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}

	before, w := FS.SnapshotDir(d)
	wantFSOK(t, w)
	delta, w := FS.DiffSnapshots(before, before)
	wantFSOK(t, w)
	if len(delta.Added)+len(delta.Removed)+len(delta.Changed) != 0 {
		t.Errorf("delta = %+v", delta)
	}

	res, w := FS.SnapshotResource(d)
	wantFSOK(t, w)
	defer res.Close()
	if res.Name() != "snapshot.json" || res.ContentType() != "application/json" {
		t.Errorf("resource = %q, %q", res.Name(), res.ContentType())
	}
	data, err := res.ReadAll()
	if err != nil || int64(len(data)) != res.Size() {
		t.Fatalf("read %d bytes: %v", len(data), err)
	}
	const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	// A dot in a key is escaped in the path.
	if got := fj.Get(data, `sub/b\.txt.sha256`).String(); got != digest {
		t.Errorf("fj.Get = %q in %s", got, data)
	}
	if got := New().WithBody(data).QueryJSONBody(`sub/b\.txt.size`).Int64(); got != 3 {
		t.Errorf("QueryJSONBody = %d", got)
	}

	missing := filepath.Join(d, "missing")
	m, w := FS.SnapshotDir(missing)
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	res2, w := FS.SnapshotResource(missing)
	wantFSFailure(t, w, 404, ReasonCodeFileNotFound, CategoryResourceLifecycle)
	if m != nil || res2 != nil {
		t.Error("results on failure")
	}
}
