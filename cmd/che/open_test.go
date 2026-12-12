package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/editor/navigation"
	"rmazur.io/chernetka/internal/remotectl"
)

func TestOpenArgs(t *testing.T) {
	pos := &content.Position{Line: 9, Col: 4}
	args := openArgs("/p/a.go", pos)
	if want := []string{"/p/a.go", "10", "5"}; !slices.Equal(args, want) {
		t.Errorf("openArgs = %q, want %q", args, want)
	}
	for _, tc := range []struct {
		args []string
		pos  *content.Position
		bad  bool
	}{
		{args: args, pos: pos},
		{args: []string{"/p/a.go"}}, // Sent by the older versions too.
		{args: []string{"/p/a.go", "0", "1"}, bad: true},
		{args: []string{"/p/a.go", "1", "x"}, bad: true},
		{args: []string{"/p/a.go", "1"}, bad: true},
		{args: nil, bad: true},
	} {
		path, pos, err := parseOpenArgs(tc.args)
		switch {
		case tc.bad:
			if err == nil {
				t.Errorf("parseOpenArgs(%q) is not an error", tc.args)
			}
		case err != nil || path != "/p/a.go" || (pos == nil) != (tc.pos == nil) || (pos != nil && *pos != *tc.pos):
			t.Errorf("parseOpenArgs(%q) = %q, %v, %v", tc.args, path, pos, err)
		}
	}
}

func TestParseLineCol(t *testing.T) {
	for in, want := range map[string]content.Position{"3:7": {Line: 2, Col: 6}, "12": {Line: 11}} {
		if got, err := parseLineCol(in); err != nil || got != want {
			t.Errorf("parseLineCol(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", ":", "a:1", "1:0"} {
		if _, err := parseLineCol(in); err == nil {
			t.Errorf("parseLineCol(%q) is not an error", in)
		}
	}
}

func TestMainEditorArgs(t *testing.T) {
	got := mainEditorArgs("/my dir", "/my dir/a.go", &content.Position{Line: 1, Col: 2})
	if want := []string{"-root", "/my dir", "-at", "2:3", "/my dir/a.go"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = mainEditorArgs("/p", "/p/a.go", nil)
	if want := []string{"-root", "/p", "/p/a.go"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEditDelegate_ExecuteOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, []byte("one\ntwo three\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := editor.NewTestHarness(t)
	ed, _, _ := newTestDelegate(t)
	ed.edit = h.Editor
	h.OpenPath = ed.openFile
	execute := func(args ...string) {
		t.Helper()
		ed.ExecuteCommand(remotectl.CommandData{Action: "open", Args: args})
		select {
		case cmd := <-h.Commands():
			cmd.DoOnEditor(h.Editor)
		case <-time.After(5 * time.Second):
			t.Fatal("no command sent to the editor")
		}
	}

	execute(path, "2", "5")
	if got := topPath(h.Editor); got != path {
		t.Fatalf("active buffer = %q, want %q", got, path)
	}
	if x, y := h.Top().Pos(); x != 4 || y != 1 {
		t.Errorf("cursor at %d:%d, want 1:4", y, x)
	}
	execute(path) // Opening without a position keeps the cursor.
	if x, y := h.Top().Pos(); x != 4 || y != 1 {
		t.Errorf("cursor at %d:%d, want 1:4", y, x)
	}
}

func TestEditDelegate_GoTo(t *testing.T) {
	dir := writeTestFiles(t, "notes.txt")
	path := filepath.Join(dir, "notes.txt")
	pos := content.Position{Line: 1, Col: 2}

	t.Run("sent to the main editor", func(t *testing.T) {
		ed, _, _ := newTestDelegate(t)
		ed.root = dir
		var sent []remotectl.CommandData
		ed.sendCommand = func(cmd *remotectl.CommandData) error {
			sent = append(sent, *cmd)
			return nil
		}
		ed.edit.GoToPath = ed.goTo
		(&editor.GoTo{Location: navigation.Location{Path: "notes.txt", Position: pos}}).DoOnEditor(ed.edit)
		if len(sent) != 1 || sent[0].Action != "open" || !slices.Equal(sent[0].Args, []string{path, "2", "3"}) {
			t.Errorf("sent %+v", sent)
		}
		if ed.edit.Top() != nil {
			t.Error("the file is opened in the directory browser")
		}
	})

	t.Run("main editor is started", func(t *testing.T) {
		ed, _, _ := newTestDelegate(t)
		ed.root = dir
		var started [][]string
		ed.sendCommand = func(*remotectl.CommandData) error { return os.ErrNotExist }
		ed.startMainEditor = func(args []string) error {
			started = append(started, args)
			return nil
		}
		if !ed.goTo(editor.Location{Path: path, Position: pos}) {
			t.Error("not shown in the main editor")
		}
		if len(started) != 1 || !slices.Equal(started[0][len(started[0])-3:], []string{"-at", "2:3", path}) {
			t.Errorf("started %q", started)
		}
	})

	t.Run("shown here without the main editor", func(t *testing.T) {
		ed, _, _ := newTestDelegate(t)
		ed.root = dir
		ed.sendCommand = func(*remotectl.CommandData) error { return os.ErrNotExist }
		ed.startMainEditor = func([]string) error { return errors.New("no terminal") }
		ed.edit.GoToPath = ed.goTo
		ed.edit.OpenPath = ed.openFile
		(&editor.GoTo{Location: navigation.Location{Path: path, Position: pos}}).DoOnEditor(ed.edit)
		if got := topPath(ed.edit); got != path {
			t.Errorf("active buffer = %q, want %q", got, path)
		}
	})
}
