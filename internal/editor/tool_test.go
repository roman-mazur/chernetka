package editor

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor/input"
)

// toolTestEditor returns an editor with a.txt open and a list of locations in b.txt shown in the tool buffer.
func toolTestEditor(t *testing.T) (e *Editor, a, b string) {
	t.Helper()
	dir := t.TempDir()
	a, b = filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	for p, text := range map[string]string{a: "a1\na2\n", b: "b1\nb2\nb3\nb4\n"} {
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e = &Editor{Root: dir, cmdChannel: make(chan Command, 16)}
	e.rPrefs = newRenderPrefs()
	(&OpenFile{Path: a}).DoOnEditor(e)
	t.Cleanup(func() {
		for !e.pop() {
		}
	})
	e.showTool(&ToolList{Title: "results", Items: []ToolItem{
		{Text: "group"},
		{Location: Location{Path: b, Position: content.Position{Line: 1}}, Text: "b2"},
		{Location: Location{Path: b, Position: content.Position{Line: 3, Col: 1}}, Text: "b4"},
	}})
	return e, a, b
}

func checkTop(t *testing.T, e *Editor, path string, pos content.Position) {
	t.Helper()
	top := e.Top()
	if !samePath(top.Path, path) || top.c() != pos {
		t.Errorf("top buffer is %s at %s, want %s at %s", top.Path, top.c(), path, pos)
	}
}

func TestEditor_ToolKeys(t *testing.T) {
	t.Run("list is focused at the first location", func(t *testing.T) {
		e, a, _ := toolTestEditor(t)
		if !e.tool.focused || e.active() != e.toolBuf {
			t.Fatal("the list is not focused")
		}
		if got := e.toolBuf.c().Line; got != 1 {
			t.Errorf("selected item %d, want 1", got)
		}
		// Normal mode commands don't apply to the list.
		e.handleInput([]byte("ix"))
		if e.toolBuf.mode != ModeReview || e.toolBuf.Content.Lines()[1].String() != "b.txt:2: b2" {
			t.Error("the list is changed")
		}
		checkTop(t, e, a, content.Position{})
	})

	t.Run("enter goes to the location focusing the buffer", func(t *testing.T) {
		e, _, b := toolTestEditor(t)
		e.handleInput([]byte("j\r"))
		checkTop(t, e, b, content.Position{Line: 3, Col: 1})
		if e.tool.focused || e.toolBuf == nil {
			t.Error("the list must stay shown without the focus")
		}
		// The keys go to the buffer.
		e.handleInput([]byte("k"))
		checkTop(t, e, b, content.Position{Line: 2, Col: 1})
	})

	t.Run("alt+down and alt+up step through the locations", func(t *testing.T) {
		e, a, b := toolTestEditor(t)
		e.handleInput([]byte{0x0a}) // Ctrl+J: back to the buffer.
		if e.tool.focused {
			t.Fatal("ctrl+j does not switch the focus")
		}
		checkTop(t, e, a, content.Position{})
		e.handleInput([]byte("\x1b[1;3B")) // Alt+Down
		checkTop(t, e, b, content.Position{Line: 3, Col: 1})
		e.handleInput([]byte("\x1b[1;3B")) // No more items: stays.
		checkTop(t, e, b, content.Position{Line: 3, Col: 1})
		e.handleInput([]byte("\x1b[1;3A")) // Alt+Up
		checkTop(t, e, b, content.Position{Line: 1})
		e.handleInput([]byte("\x1b[1;3A")) // The header is skipped.
		checkTop(t, e, b, content.Position{Line: 1})
		if e.tool.focused {
			t.Error("stepping moved the focus")
		}
	})

	t.Run("esc closes and ctrl+j shows the list again", func(t *testing.T) {
		e, _, _ := toolTestEditor(t)
		e.handleInput([]byte("j"))
		e.handleInput([]byte{0x1b})
		if e.toolBuf != nil || e.tool.focused {
			t.Fatal("esc does not close the list")
		}
		e.handleInput([]byte{0x0a})
		if e.toolBuf == nil || !e.tool.focused || e.toolBuf.c().Line != 2 {
			t.Error("ctrl+j does not show the list with its selection")
		}
	})

	t.Run("command line focuses the buffer", func(t *testing.T) {
		e, a, _ := toolTestEditor(t)
		e.handleInput([]byte{0x0c}) // Ctrl+L
		if e.tool.focused || e.status.cmd == nil || e.status.cmd.buf.Path != a {
			t.Error("the command line is not opened for the top buffer")
		}
	})

	t.Run("updated list keeps the selection", func(t *testing.T) {
		e, _, b := toolTestEditor(t)
		e.handleInput([]byte("j"))
		tl := e.tool.list
		tl.Items = append(tl.Items, ToolItem{Location: Location{Path: b}, Text: "b1"})
		e.showTool(tl)
		if got := e.toolBuf.c().Line; got != 2 {
			t.Errorf("selected item %d, want 2", got)
		}
	})
}

func TestEditor_ToolKeys_EmptyList(t *testing.T) {
	e, a, _ := toolTestEditor(t)
	e.showTool(&ToolList{Title: "no references"})
	// The keys found by the monkey test crashing the editor.
	e.handleInput([]byte("\x1b[C\x1b[B\x1b[Fjhl$0G\r"))
	checkTop(t, e, a, content.Position{})
	e.handleInput([]byte("q"))
	if e.toolBuf != nil {
		t.Error("the empty list is not closed")
	}
}

func TestEditor_ToolMouse(t *testing.T) {
	e, a, b := toolTestEditor(t)
	e.focusTool(false)
	e.render(bufio.NewWriter(io.Discard)) // Lay the buffers out.
	tb := e.toolBuf

	// A click on the last item selects it focusing the list.
	row := tb.y + 2 + 1 // 1-based
	e.handleMouse(input.Press(input.MouseButtonLeft, 5, row))
	e.handleMouse(input.Release(input.MouseButtonLeft, 5, row))
	if !e.tool.focused || tb.c().Line != 2 {
		t.Fatalf("click: focused %t, selected %d", e.tool.focused, tb.c().Line)
	}
	checkTop(t, e, a, content.Position{})

	// A double click goes there.
	e.handleMouse(input.Press(input.MouseButtonLeft, 5, row))
	e.handleMouse(input.Release(input.MouseButtonLeft, 5, row))
	checkTop(t, e, b, content.Position{Line: 3, Col: 1})
	if e.tool.focused {
		t.Error("the list is focused after going to the item")
	}

	// A click on the buffer content moves the focus there.
	e.focusTool(true)
	e.mouseHandler.lastPressAt = e.mouseHandler.lastPressAt.Add(-2 * mouseDelayDoubleClick)
	e.handleMouse(input.Press(input.MouseButtonLeft, 5, 1))
	e.handleMouse(input.Release(input.MouseButtonLeft, 5, 1))
	if e.tool.focused {
		t.Error("the list is focused after clicking the buffer")
	}
}

func TestEditor_ToolGoToElsewhere(t *testing.T) {
	t.Run("the list keeps the focus", func(t *testing.T) {
		e, a, b := toolTestEditor(t)
		var shown []Location
		e.GoToPath = func(loc Location) bool {
			shown = append(shown, loc)
			return true
		}
		e.handleInput([]byte("\rj\r"))
		want := []Location{{Path: b, Position: content.Position{Line: 1}}, {Path: b, Position: content.Position{Line: 3, Col: 1}}}
		if !slices.Equal(shown, want) {
			t.Errorf("shown %v, want %v", shown, want)
		}
		if !e.tool.focused {
			t.Error("the list lost the focus")
		}
		checkTop(t, e, a, content.Position{})
	})

	t.Run("not shown elsewhere", func(t *testing.T) {
		e, _, b := toolTestEditor(t)
		e.GoToPath = func(Location) bool { return false }
		e.handleInput([]byte("\r"))
		checkTop(t, e, b, content.Position{Line: 1})
		if e.tool.focused {
			t.Error("the list keeps the focus")
		}
	})
}
