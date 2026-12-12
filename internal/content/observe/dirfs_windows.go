package observe

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
)

// dirFS returns the file system of the directory, like os.DirFS, reading the directories without
// preventing their removal.
//
// os.Open does not share the opened file for deleting: while a directory is read, removing it
// fails with a sharing violation. The shown directories are read again every time they change,
// so removing an expanded one, like with rm -rf or git checkout, would fail now and then.
func dirFS(dir string) fs.FS { return deletableDirFS{FS: os.DirFS(dir), dir: dir} }

type deletableDirFS struct {
	fs.FS // os.DirFS
	dir   string
}

// ReadDir reads the directory like os.DirFS, sorting the entries by name. If the directory cannot
// be opened, it's read with os.DirFS, which reports the error, and opens the paths over MAX_PATH.
func (f deletableDirFS) ReadDir(name string) ([]fs.DirEntry, error) {
	local, err := filepath.Localize(name)
	if err != nil || f.dir == "" {
		return fs.ReadDir(f.FS, name)
	}
	d, err := openDir(filepath.Join(f.dir, local))
	if err != nil {
		return fs.ReadDir(f.FS, name)
	}
	defer d.Close()

	entries, err := d.ReadDir(-1)
	if pe, ok := err.(*fs.PathError); ok {
		pe.Path = name // Like os.DirFS.
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, err
}

// openDir opens the directory for reading its entries, like os.Open, but shares it for deleting too.
func openDir(p string) (*os.File, error) {
	p16, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: p, Err: err}
	}
	h, err := windows.CreateFile(p16, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0) // The flag is needed for directories.
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: p, Err: err}
	}
	return os.NewFile(uintptr(h), p), nil
}
