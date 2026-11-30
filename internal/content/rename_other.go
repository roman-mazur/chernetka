//go:build !windows

package content

import "os"

// replaceFile renames the file, replacing the destination.
func replaceFile(src, dst string) error {
	return os.Rename(src, dst)
}
