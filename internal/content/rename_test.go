package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Another reader of the file, like the file watch of the editor, does not fail saving:
// Windows refuses to replace a file while it's open.
func TestSave_OpenDestination(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "out.txt")
	must(t, os.WriteFile(dst, []byte("old"), 0o600))
	f, err := os.Open(dst)
	must(t, err)
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		time.Sleep(50 * time.Millisecond)
		_ = f.Close()
	}()
	defer func() { <-closed }()

	content, _, err := LoadFullText(strings.NewReader("new"))
	must(t, err)
	_, err = Save(&content, dst)
	must(t, err)
	data, err := os.ReadFile(dst)
	must(t, err)
	if string(data) != "new" {
		t.Errorf("got %q after saving, want %q", data, "new")
	}
	assertNoTempFiles(t, filepath.Dir(dst))
}
