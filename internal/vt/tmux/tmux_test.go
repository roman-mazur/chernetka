package tmux

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startServer starts a private tmux server, the test process pretends to run in its only pane.
// The tmux server of the user is not touched. It returns the directory for the files of the test.
func startServer(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	// Unix socket paths are limited in length, so the directory is not based on t.TempDir.
	dir, err := os.MkdirTemp("", "chetmux")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "sock")

	cmd := exec.Command("tmux", "-S", sock, "-f", os.DevNull, "new-session", "-d",
		"-x", "160", "-y", "50", "-P", "-F", "#{pid},#{pane_id}", "sleep 60")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TMUX") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("cannot start tmux: %s, output: %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "-S", sock, "kill-server").Run() })

	pid, paneID, _ := strings.Cut(strings.TrimSpace(string(out)), ",")
	t.Setenv("TMUX", sock+","+pid+",0")
	t.Setenv("TMUX_PANE", paneID)
	t.Setenv("TERM_PROGRAM", "tmux")
	return dir
}

func tmuxRun(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSplit(t *testing.T) {
	dir := startServer(t)
	for _, tc := range []struct{ direction, edge string }{
		{"right", "#{pane_at_left}"},
		{"down", "#{pane_at_top}"},
	} {
		t.Run(tc.direction, func(t *testing.T) {
			wd := filepath.Join(dir, tc.direction, "a#S dir;")
			if err := os.MkdirAll(wd, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Chdir(wd)
			t.Setenv("PATH", os.Getenv("PATH")+":/che-test")

			out := filepath.Join(wd, "out")
			const script = `printf '%s\n' "$PWD" "$PATH" "$CHE_TAB" "$@" > "$0.tmp" && mv "$0.tmp" "$0" && exec sleep 60`
			special := []string{"it's", "a b", "$HOME", "#{pane_id}", "end;", `"`, "-x", ""}
			command := append([]string{"sh", "-c", script, out}, special...)
			if err := Split(tc.direction, []string{"CHE_TAB=tab;"}, command...); err != nil {
				t.Fatal(err)
			}
			newPane := tmuxRun(t, "display-message", "-p", "#{pane_id}")
			if newPane == os.Getenv("TMUX_PANE") {
				newPane = tmuxRun(t, "list-panes", "-f", "#{pane_active}", "-F", "#{pane_id}")
			}
			t.Cleanup(func() { _, _ = run("kill-pane", "-t", newPane) })

			var got []byte
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				var err error
				if got, err = os.ReadFile(out); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the command did not run:", err)
				}
			}
			want := strings.Join(append([]string{wd, os.Getenv("PATH"), "tab;"}, special...), "\n") + "\n"
			if string(got) != want {
				t.Errorf("got %q, want %q", got, want)
			}
			if at := tmuxRun(t, "display-message", "-p", "-t", newPane, tc.edge); at != "0" {
				t.Errorf("the new pane is not split %s", tc.direction)
			}
		})
	}
}

func TestSplit_SingleArgument(t *testing.T) {
	dir := startServer(t)
	// The path must not be interpreted by a shell.
	bin := filepath.Join(dir, "it's a $bin")
	out := filepath.Join(dir, "out")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch "+out+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Split("down", nil, bin); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(out); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the command did not run")
		}
	}
}

func TestWindowID(t *testing.T) {
	startServer(t)
	id := func(paneID string) string {
		t.Helper()
		t.Setenv("TMUX_PANE", paneID)
		res, err := WindowID()
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	first := os.Getenv("TMUX_PANE")
	split := tmuxRun(t, "split-window", "-d", "-t", first, "-P", "-F", "#{pane_id}", "sleep 60")
	other := tmuxRun(t, "new-window", "-P", "-F", "#{pane_id}", "sleep 60") // It becomes the active one.
	if id(first) != id(split) {
		t.Errorf("different IDs in the same window: %q, %q", id(first), id(split))
	}
	if id(first) == id(other) {
		t.Errorf("the same ID in different windows: %q", id(first))
	}
}

func TestNotDetected(t *testing.T) {
	// A terminal started from a tmux pane.
	t.Setenv("TMUX", "/nonexistent,1,0")
	t.Setenv("TMUX_PANE", "%0")
	t.Setenv("TERM_PROGRAM", "ghostty")
	if err := Split("right", nil, "true"); !errors.Is(err, ErrNotDetected) {
		t.Errorf("Split: %v, want %v", err, ErrNotDetected)
	}
	if _, err := WindowID(); !errors.Is(err, ErrNotDetected) {
		t.Errorf("WindowID: %v, want %v", err, ErrNotDetected)
	}
}
