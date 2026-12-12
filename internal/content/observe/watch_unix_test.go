//go:build unix

package observe

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

// A named pipe is not read: opening it would wait for a writer.
func TestFile_NamedPipe(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if u := receive(t, newObserver(t).File(t.Context(), p, testDebounce)); !errors.Is(u.Error, ErrNotRegular) {
		t.Errorf("got %+v, want ErrNotRegular", u)
	}
}
