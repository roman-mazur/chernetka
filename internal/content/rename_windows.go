package content

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

const (
	renameRetryTimeout  = 500 * time.Millisecond
	renameRetryInterval = 5 * time.Millisecond
)

// replaceFile renames the file, replacing the destination. Windows refuses to replace a file that
// is open, for example, when it's being read to reload a buffer, or scanned by an antivirus.
// Such a file is closed soon, so renaming is retried for a while.
func replaceFile(src, dst string) error {
	for deadline := time.Now().Add(renameRetryTimeout); ; time.Sleep(renameRetryInterval) {
		err := os.Rename(src, dst)
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		if info, statErr := os.Stat(dst); statErr == nil && info.IsDir() {
			return err // Access is always denied.
		}
		if time.Now().After(deadline) {
			return err
		}
	}
}
