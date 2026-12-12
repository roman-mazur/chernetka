//go:build !windows

package observe

import (
	"io/fs"
	"os"
)

// dirFS returns the file system of the directory, see the Windows version.
func dirFS(dir string) fs.FS { return os.DirFS(dir) }
