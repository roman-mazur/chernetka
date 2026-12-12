package observe

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A directory is removed while it's read: os.Open would fail the removal with a sharing violation.
func TestOpenDir_Removed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a")
	mkdir(t, dir)
	writeFile(t, filepath.Join(dir, "x.txt"), "x")
	d, err := openDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
}

func TestDirFS_ReadDir(t *testing.T) {
	root, err := filepath.Abs("testdata/dirs")
	if err != nil {
		t.Fatal(err)
	}
	fsys, want := dirFS(root), os.DirFS(root)
	for _, name := range []string{".", "sample1", "missing", "sample1/missing", "../dirs", `sample1\..`, "c:"} {
		got, err := fs.ReadDir(fsys, name)
		wantEntries, wantErr := fs.ReadDir(want, name)
		if !slices.EqualFunc(got, wantEntries, func(a, b fs.DirEntry) bool {
			return a.Name() == b.Name() && a.Type() == b.Type()
		}) {
			t.Errorf("%s: got %v, want %v", name, got, wantEntries)
		}
		if (err == nil) != (wantErr == nil) || err != nil && err.Error() != wantErr.Error() {
			t.Errorf("%s: got error %v, want %v", name, err, wantErr)
		}
	}
	if _, err := fs.ReadDir(fsys, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want not exist", err)
	}
}
