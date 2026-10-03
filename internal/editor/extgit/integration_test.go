package extgit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/logger"
)

// testRepo creates a git repository in a temporary directory, skipping the test
// if git is not installed.
func testRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-q")
	return dir
}

// gitCmd runs git in dir isolated from the user configuration.
func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s\n%s", args, err, out)
	}
}

// commit writes the files and commits them.
func commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		gitCmd(t, dir, "add", name)
	}
	gitCmd(t, dir, "commit", "-q", "-m", "test")
}

// openFile starts an editor with the extension and a buffer of the file at path
// with the text.
func openFile(t *testing.T, path, text string) (*editor.TestHarness, *Integration) {
	t.Helper()
	ext := &Integration{PollInterval: 10 * time.Millisecond}
	ext.LogEmbed = logger.Embed(t.Logf)
	h := editor.NewTestHarness(t)
	h.Extend(ext)
	if err := h.OpenReader(path, strings.NewReader(text)); err != nil {
		t.Fatal(err)
	}
	h.Run(t)
	t.Cleanup(func() { _ = ext.Close() })
	return h, ext
}

// waitChanges waits until the line changes of the active buffer are want.
func waitChanges(t *testing.T, h *editor.TestHarness, want []editor.LineChange) {
	t.Helper()
	var got []editor.LineChange
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		h.Post(t, editor.CommandFunc(func(e *editor.Editor) {
			if lcp, ok := editor.FindExtData[editor.LineChangesProvider](e.Top()); ok {
				got = slices.Clone(lcp.LineChanges())
			}
		}))
		if slices.Equal(got, want) {
			return
		}
	}
	t.Fatalf("got changes %v, want %v", got, want)
}

func TestIntegration_Changes(t *testing.T) {
	dir := testRepo(t)
	commit(t, dir, map[string]string{"pkg/a.txt": "a\nb\nc\n"})
	path := filepath.Join(dir, "pkg", "a.txt")

	h, _ := openFile(t, path, "a\nB\nc\nd\n")
	waitChanges(t, h, []editor.LineChange{unch, mod, unch, ins, unch})

	// Deleting the first character modifies the first line.
	h.SendInput(t, []byte("x"))
	waitChanges(t, h, []editor.LineChange{mod, mod, unch, ins, unch})

	// A commit outside the editor makes the buffer text the committed one.
	commit(t, dir, map[string]string{"pkg/a.txt": "\nB\nc\nd\n"})
	waitChanges(t, h, []editor.LineChange{unch, unch, unch, unch, unch})
}

func TestIntegration_Untracked(t *testing.T) {
	dir := testRepo(t)
	commit(t, dir, map[string]string{"a.txt": "a\n"})
	path := filepath.Join(dir, "new.txt")
	if lines, ok := headLines(context.Background(), path); ok {
		t.Errorf("an untracked file has the committed lines %q", lines)
	}

	// Once committed, it's compared.
	h, _ := openFile(t, path, "new\nfile")
	commit(t, dir, map[string]string{"new.txt": "new"})
	waitChanges(t, h, []editor.LineChange{unch, ins})
}

func TestGitDir(t *testing.T) {
	dir := testRepo(t)
	if _, ok := gitDir(context.Background(), dir); !ok {
		t.Error("no git directory of a repository")
	}
	if path, ok := gitDir(context.Background(), os.TempDir()); ok {
		t.Errorf("got a git directory %s outside of repositories", path)
	}
}

func TestIntegration_NoData(t *testing.T) {
	ext := new(Integration)
	defer ext.Close()

	var edit editor.Editor
	edit.Extend(ext)
	if err := edit.OpenReader("", strings.NewReader("piped")); err != nil {
		t.Fatal(err)
	}
	if data := edit.Top().ExtensionData(ext.ID()); data != nil {
		t.Error("a buffer without a file has extension data")
	}

	edit.OpenDir(t.TempDir(), nil)
	if data := edit.Top().ExtensionData(ext.ID()); data != nil {
		t.Error("a directory buffer has extension data")
	}
}
