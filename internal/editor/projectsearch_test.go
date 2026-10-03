package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rmazur.io/chernetka/internal/content"
)

// grepTestEditor returns an editor in a project with a.txt and b.txt, with a.txt open.
func grepTestEditor(t *testing.T) (e *Editor, a, b string) {
	t.Helper()
	dir := t.TempDir()
	a, b = filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	for p, text := range map[string]string{a: "one\nfoo two\n", b: "\tbar foo\nFoo\n"} {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e = &Editor{Root: dir, cmdChannel: make(chan Command, 16)}
	e.rPrefs = newRenderPrefs()
	(&OpenFile{Path: a}).DoOnEditor(e)
	t.Cleanup(func() {
		e.stopProjectSearch()
		for !e.pop() {
		}
	})
	return e, a, b
}

// finishGrep runs the commands sent to the loop until the project search is over.
func finishGrep(t *testing.T, e *Editor) {
	t.Helper()
	for e.grep.run != nil {
		runQueuedCommand(t, e)
	}
}

func TestEditor_ProjectSearch(t *testing.T) {
	t.Run("ctrl+g searches the project", func(t *testing.T) {
		e, _, b := grepTestEditor(t)
		e.handleInput([]byte("\x07foo"))
		if !prompting[*grepPrompt](e) {
			t.Fatal("no project search prompt")
		}
		e.handleInput([]byte("\r"))
		if e.status.cmd != nil || e.toolBuf == nil || !e.tool.focused {
			t.Fatal("the results are not shown")
		}
		finishGrep(t, e)
		got := locations(e.tool.list.Items)
		want := []string{"a.txt:2:0: foo two", "b.txt:1:5: bar foo", "b.txt:2:0: Foo"}
		if !slices.Equal(got, want) {
			t.Errorf("found %q, want %q", got, want)
		}
		if title, want := e.tool.list.Title, `grep "foo"  (3 matches in 2 files)`; title != want {
			t.Errorf("title %q, want %q", title, want)
		}

		e.handleInput([]byte("j\r"))
		checkTop(t, e, b, content.Position{Col: 5})
		if e.tool.focused {
			t.Error("the list keeps the focus")
		}
	})

	t.Run("unsaved changes are searched", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.handleInput([]byte("ifoo \x1b"))
		e.handleInput([]byte("\x07two\r"))
		finishGrep(t, e)
		if got, want := locations(e.tool.list.Items), []string{"a.txt:2:4: foo two"}; !slices.Equal(got, want) {
			t.Errorf("found %q, want %q", got, want)
		}
		e.handleInput([]byte("\x07Foo\r"))
		finishGrep(t, e)
		if got, want := locations(e.tool.list.Items), []string{"b.txt:2:0: Foo"}; !slices.Equal(got, want) {
			t.Errorf("found %q, want %q", got, want)
		}
		e.handleInput([]byte("\x07"))
		e.handleInput([]byte("\x1b[A")) // ↑ recalls the last pattern.
		if c := e.status.cmd; c == nil || c.text != "Foo" {
			t.Errorf("command line %+v, want the last pattern", c)
		}
	})

	t.Run("ex command", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.handleInput([]byte(":grep ^Foo\r"))
		finishGrep(t, e)
		if got, want := locations(e.tool.list.Items), []string{"b.txt:2:0: Foo"}; !slices.Equal(got, want) {
			t.Errorf("found %q, want %q", got, want)
		}
	})

	t.Run("no matches", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.handleInput([]byte("\x07nothing\r"))
		finishGrep(t, e)
		if title, want := e.tool.list.Title, `grep "nothing"  (no matches)`; title != want {
			t.Errorf("title %q, want %q", title, want)
		}
	})

	t.Run("invalid pattern", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.handleInput([]byte("\x07a("))
		if p, ok := e.status.cmd.prompt.(*grepPrompt); !ok || p.failure == "" {
			t.Fatal("the invalid pattern is not reported")
		}
		e.handleInput([]byte("\r"))
		if e.toolBuf != nil || e.grep.run != nil {
			t.Error("the invalid pattern is searched")
		}
	})

	t.Run("new search cancels the running one", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.searchProject("foo")
		first := e.grep.run
		e.searchProject("two")
		if first.cancel == nil || e.grep.run == first {
			t.Fatal("the second search is not started")
		}
		finishGrep(t, e)
		// The results of the first search are ignored.
		e.addGrepResults(first, []ToolItem{{Location: Location{Path: "x"}}}, 1, true, false)
		if got, want := locations(e.tool.list.Items), []string{"a.txt:2:4: foo two"}; !slices.Equal(got, want) {
			t.Errorf("found %q, want %q", got, want)
		}
	})

	t.Run("updates keep the focus and the closed list", func(t *testing.T) {
		e, _, _ := grepTestEditor(t)
		e.searchProject("foo")
		run := e.grep.run
		e.handleInput([]byte{0x0a}) // Ctrl+J: back to the buffer.
		e.addGrepResults(run, []ToolItem{{Location: Location{Path: "x"}}}, 1, false, false)
		if e.tool.focused || e.toolBuf == nil {
			t.Errorf("the update moved the focus or hid the list")
		}
		e.handleInput([]byte{0x0a, 0x1b}) // Close the list.
		e.addGrepResults(run, []ToolItem{{Location: Location{Path: "y"}}}, 1, false, false)
		if e.toolBuf != nil {
			t.Error("the update shows the closed list")
		}
		if e.tool.list.Title != `grep "foo"  (2 matches in 2 files, searching…)` {
			t.Errorf("title %q", e.tool.list.Title)
		}

		// Another list replaces the results and stops the search.
		other := &ToolList{Title: "other"}
		e.showTool(other)
		e.addGrepResults(run, nil, 0, false, false)
		if e.grep.run != nil || e.tool.list != other {
			t.Error("the search goes on after its list is replaced")
		}
	})
}
