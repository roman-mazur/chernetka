package editor

import (
	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/symbol"
	"rmazur.io/chernetka/internal/editor/input"
)

func reviewInput(buf *Buffer, k input.Key, prefs *RenderPrefs) (quit bool) {
	switch k.Special {
	case input.CursorMove:
		buf.handleCursor(k.Cursor, k.Mod, prefs)

	// Esc: clear selection and search highlights.
	case input.Esc:
		buf.cancelSelection()
		buf.search = nil

	// Enter == move down.
	case input.Enter:
		RelMove{Dy: 1}.DoOnBuffer(buf, *prefs)

	// Delete == 'x'.
	case input.Delete:
		if k.Mod == 0 {
			return reviewCommand(buf, 'x', prefs)
		}

	case input.Text:
		if k.Mod == 0 {
			return reviewCommand(buf, k.Rune, prefs)
		}
	}
	return false
}

// reviewCommand runs the command typed with a single character.
func reviewCommand(buf *Buffer, r rune, prefs *RenderPrefs) (quit bool) {
	lines := buf.Content.Lines()
	switch r {
	// Quit.
	case 'q':
		return !buf.dirty

	// Tab size.
	case '+', '=':
		prefs.tabsScaleUp()
	case '-':
		prefs.tabsScaleDown()

	// Search.
	case 'n':
		buf.searchMove(1)
	case 'N':
		buf.searchMove(-1)

	// Structure selection.
	case 'v':
		ExpandSelection.DoOnBuffer(buf, *prefs)
	case 'V':
		ShrinkSelection.DoOnBuffer(buf, *prefs)

	// Copy to clipboard.
	case 'y':
		ClipboardCopy.DoOnBuffer(buf, *prefs)

	// Switch mode.
	case 'i':
		buf.setMode(ModeInsert)
	case 'a':
		c := buf.c()
		line := lines[c.Line].String()
		if c.Col < len(line) {
			c.Col = symbol.NextClusterEnd(line, c.Col)
			buf.updateCursor(c)
		}
		buf.setMode(ModeInsert)
	case 'A':
		c := buf.c()
		c.Col = lines[c.Line].Len()
		buf.updateCursor(c)
		buf.setMode(ModeInsert)
	case 'o':
		if !buf.canEdit() {
			return false
		}
		buf.cancelSelection()
		// The new line is undone together with the text typed in it.
		buf.setMode(ModeInsert)
		next := buf.c().Line + 1
		buf.Mutate().Insert(next, content.TextLine(""))
		buf.updateCursor(content.Position{Line: next})

	// Delete.
	case 'x':
		if !buf.canEdit() {
			return false
		}
		if buf.HasSelection() {
			DeleteSelection.DoOnBuffer(buf, *prefs)
			return false
		}
		buf.cancelSelection()
		line := lines[buf.c().Line].String()
		if buf.c().Col < len(line) {
			end := symbol.NextClusterEnd(line, buf.c().Col)
			buf.Mutate().Update(buf.c().Line, content.TextLine(line[:buf.c().Col]+line[end:]))
		}

	// Commands.
	case 'h':
		RelMove{Dx: -1}.DoOnBuffer(buf, *prefs)
	case 'l':
		RelMove{Dx: 1}.DoOnBuffer(buf, *prefs)
	case 'j':
		RelMove{Dy: 1}.DoOnBuffer(buf, *prefs)
	case 'k':
		RelMove{Dy: -1}.DoOnBuffer(buf, *prefs)
	case '0':
		MoveHome.DoOnBuffer(buf, *prefs)
	case '$':
		MoveEnd.DoOnBuffer(buf, *prefs)
	case 'g':
		MoveContentStart.DoOnBuffer(buf, *prefs)
	case 'G':
		MoveContentEnd.DoOnBuffer(buf, *prefs)
	// Page scrolling forward and backward. This will keep top or bottom line visible.
	case ' ':
		ScreenMove{ScreenD: 1}.DoOnBuffer(buf, *prefs)
	case 'b':
		ScreenMove{ScreenD: -1}.DoOnBuffer(buf, *prefs)
	}
	return false
}
