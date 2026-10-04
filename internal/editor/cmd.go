package editor

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/symbol"
	"rmazur.io/chernetka/internal/editor/clipb"
	"rmazur.io/chernetka/internal/editor/input"
)

// BufferCommand performs some action on a Buffer.
type BufferCommand interface {
	DoOnBuffer(buf *Buffer, prefs RenderPrefs)
}

// Command performs an action on an Editor.
type Command interface {
	DoOnEditor(e *Editor)
}

// RelMove changes the cursor by Dx and Dy.
type RelMove struct {
	Dx, Dy int
}

func (r RelMove) DoOnBuffer(buf *Buffer, prefs RenderPrefs) {
	if r.Dx != 0 {
		r.moveDx(buf)
	}
	if r.Dy != 0 {
		buf.moveDy(r.Dy, prefs.TabSize)
	}
	buf.updateSelection()
}

// moveDy moves the cursor by dy lines keeping its screen column, which differs from the byte
// offset with tabs and multibyte characters. The column is kept across the lines too short for it:
// moving further returns the cursor to the column it had before the vertical moves.
func (b *Buffer) moveDy(dy, tabSize int) {
	lines := b.Content.Lines()
	c := b.c()
	if len(lines) == 0 {
		return
	}
	if !b.vertical.valid {
		b.vertical.col = runeToScreenCol(lines[c.Line].String(), c.Col, tabSize)
	}
	c.Line = max(0, min(c.Line+dy, len(lines)-1))
	c.Col = screenColToRune(lines[c.Line].String(), b.vertical.col, tabSize)
	col := b.vertical.col
	b.updateCursor(c)
	b.vertical.col, b.vertical.valid = col, true
}

// screenColToRune returns the byte index of the character shown at the screen column,
// expanding tabs by tabSize and counting the columns the characters take. A column within
// a tab or a wide character gives that character, and a column past the line end gives
// the line length.
func screenColToRune(line string, col, tabSize int) int {
	x, i := 0, 0 // the screen column and the index where the cluster starts
	for cluster, width := range symbol.Clusters(line, tabSize) {
		if x+width > col {
			return i
		}
		x += width
		i += len(cluster)
	}
	return len(line)
}

func (r RelMove) moveDx(b *Buffer) {
	lines := b.Content.Lines()
	if len(lines) == 0 {
		return
	}
	c := b.c()
	line := lines[c.Line].String()
	d := r.Dx
	for d > 0 && c.Col < len(line) {
		c.Col = symbol.NextClusterEnd(line, c.Col)
		d--
	}
	for d < 0 && c.Col > 0 {
		c.Col = symbol.PrevClusterStart(line, c.Col)
		d++
	}
	b.updateCursor(c)
}

// ScreenMove adjusts Buffer offset and cursor position to scroll by the screen height.
// ScreenD configured the number screen to scroll (buffer offset will be capped by the content length).
// Offset calculation also does not change the buffer if the content end is already visible.
// It also tries to keep the bottom or top line visible when scrolling by one screen.
type ScreenMove struct {
	ScreenD int
}

func (sm ScreenMove) DoOnBuffer(buf *Buffer, _ RenderPrefs) {
	screenH := buf.h
	if screenH <= 0 {
		return
	}
	contentLen := buf.Content.Len()

	keepVisibleLineOffset := -1
	if sm.ScreenD < 0 {
		keepVisibleLineOffset = 1
	}
	dy := screenH*sm.ScreenD + keepVisibleLineOffset

	if sm.ScreenD == 1 && buf.offset+dy >= contentLen {
		return
	}

	buf.offset = max(0, min(buf.offset+dy, contentLen-1))
	c := buf.c()
	c.Line += dy
	buf.updateCursor(c)
	buf.updateSelection()
}

type Scroll input.ScrollDirection

func (s Scroll) DoOnBuffer(buf *Buffer, prefs RenderPrefs) {
	switch input.ScrollDirection(s) {
	case input.ScrollDirectionUp:
		buf.offset--
	case input.ScrollDirectionDown:
		buf.offset++
	case input.ScrollDirectionLeft:
		buf.xoff = max(0, buf.xoff-scrollStepX)
	case input.ScrollDirectionRight:
		// Stop when the end of the widest visible line is shown,
		// but don't jump back if the cursor has scrolled further.
		buf.xoff = min(buf.xoff+scrollStepX, max(buf.xoff, buf.maxScrollX(prefs.TabSize)))
	}
	buf.offset = max(0, min(buf.offset, buf.Content.Len()-buf.h-1))
}

// scrollStepX is how many columns the text is scrolled horizontally by one wheel event.
const scrollStepX = 2

// maxScrollX returns the horizontal scroll that shows the end of the widest visible line.
func (b *Buffer) maxScrollX(tabSize int) int {
	lines := b.Content.Lines()
	widest := 0
	for ln := b.offset; ln < b.offset+b.printableLinesCount(); ln++ {
		line := lines[ln].String()
		widest = max(widest, runeToScreenCol(line, len(line), tabSize))
	}
	return max(0, widest-b.textWidth()+1)
}

// GoToLine moves the cursor to the first non-blank character of the line with the given number
// (starting from 1, clamped to the content lines), scrolling it to the upper part of the screen if it's not visible.
type GoToLine int

func (g GoToLine) DoOnBuffer(b *Buffer, _ RenderPrefs) {
	b.cancelSelection()
	if b.Content.Len() == 0 {
		return
	}
	ln := max(0, min(int(g)-1, b.Content.Len()-1))
	line := b.Content.Lines()[ln].String()
	b.updateCursor(content.Position{Line: ln, Col: len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))})
	b.noKeyboard = false
	b.reveal = true
}

type BufferCommandFunc func(b *Buffer, prefs RenderPrefs)

func (f BufferCommandFunc) DoOnBuffer(buf *Buffer, prefs RenderPrefs) { f(buf, prefs) }

var (
	// MoveHome moves the cursor to the first non-whitespace symbol of the line.
	// If the cursor is already within the leading whitespace (or right after it),
	// it moves to the beginning of the line.
	MoveHome = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		if b.Content.Len() == 0 {
			return
		}
		c := b.c()
		line := b.Content.Lines()[c.Line].String()
		indent := len(line) - len(strings.TrimLeftFunc(line, unicode.IsSpace))
		if c.Col <= indent {
			c.Col = 0
		} else {
			c.Col = indent
		}
		b.updateCursor(c)
		b.updateSelection()
	})
	// MoveEnd moves the cursor to the end of the line.
	MoveEnd = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		c := b.c()
		c.Col = b.Content.Lines()[c.Line].Len()
		b.updateCursor(c)
		b.updateSelection()
	})
	// MoveContentStart moves the cursor to the first line.
	MoveContentStart = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		b.updateCursor(content.Position{Col: b.c().Col})
		b.offset = 0
		b.updateSelection()
	})
	// MoveContentEnd moves the cursor to the last line.
	MoveContentEnd = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		linesCnt := b.Content.Len()
		if linesCnt == 0 {
			return
		}
		b.updateCursor(content.Position{Line: linesCnt - 1, Col: b.c().Col})
		b.offset = max(0, b.c().Line-b.h)
		b.updateSelection()
	})
	// StartTextSelection begins selecting text at the current cursor position.
	// A selection ending at the cursor (e.g., a selected word) is extended instead.
	StartTextSelection = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		if b.selecting {
			return
		}
		b.selecting = true
		if n := len(b.sel); n > 0 && b.sel[n-1].End == b.c() {
			return
		}
		b.sel = []content.Span{{b.c(), b.c()}}
	})
	// StopTextSelection finishes selecting text at the current cursor position.
	StopTextSelection = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		if !b.selecting {
			return
		}
		b.updateSelection()
		b.selecting = false
	})
	// SelectWord adjusts the buffer selection to select the word at the current cursor.
	SelectWord = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		b.cancelSelection()
		if b.Content.Len() == 0 {
			return
		}
		line := b.Content.Lines()[b.c().Line].String()

		start := b.c().Col
		for start > 0 {
			r, size := utf8.DecodeLastRuneInString(line[:start])
			if isWordRune(r) {
				start -= size
			} else {
				break
			}
		}

		end := b.c().Col
		for end < len(line) {
			r, size := utf8.DecodeRuneInString(line[end:])
			if isWordRune(r) {
				end += size
			} else {
				break
			}
		}

		if end > start {
			b.sel = append(b.sel, content.Span{
				Start: content.Position{Line: b.c().Line, Col: start},
				End:   content.Position{Line: b.c().Line, Col: end},
			})
			b.updateCursor(content.Position{Line: b.c().Line, Col: end})
		}
	})
	// SelectLine adjusts the buffer selection to select the whole line at the current cursor,
	// including its line break, and moves the cursor to the selection end.
	SelectLine = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		b.cancelSelection()
		if b.Content.Len() == 0 {
			return
		}
		end := content.Position{Line: b.c().Line + 1}
		if end.Line == b.Content.Len() {
			end = content.Position{Line: b.c().Line, Col: b.Content.Lines()[b.c().Line].Len()}
		}
		b.sel = []content.Span{{Start: content.Position{Line: b.c().Line}, End: end}}
		b.updateCursor(end)
	})
	// DeleteSelection command deletes currently selected content in the buffer adjusting the cursor position.
	DeleteSelection = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		m := b.Mutate()
		for _, span := range slices.Backward(b.Selection()) {
			b.updateCursor(content.DeleteSpan(m, span))
		}
		b.cancelSelection()
	})
	// ClipboardCopy copies selected text to the clipboard.
	ClipboardCopy = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		clipboard.Write(b.SelectedText())
	})
	// ClipboardCut copies selected text to the clipboard and removes it from the buffer.
	ClipboardCut = BufferCommandFunc(func(b *Buffer, prefs RenderPrefs) {
		if !b.HasSelection() || !b.canEdit() {
			return
		}
		clipboard.Write(b.SelectedText())
		DeleteSelection.DoOnBuffer(b, prefs)
	})
	// ClipboardPaste inserts the clipboard text at the cursor position.
	ClipboardPaste = BufferCommandFunc(func(b *Buffer, prefs RenderPrefs) {
		PasteText(clipboard.Read()).DoOnBuffer(b, prefs)
	})

	// Undo command reverts the last edit on the top buffer content if it's supported.
	Undo = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		ur, ok := b.Mutate().(content.UndoRedo)
		if !ok {
			return
		}
		if ur.HasUndo() {
			b.cancelSelection()
			b.updateCursor(ur.Undo())
			b.noKeyboard = false
			b.reveal = true
		}
	})
	// Redo command re-applies previously reverted change on the buffer content if it's supported.
	Redo = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		ur, ok := b.Mutate().(content.UndoRedo)
		if !ok {
			return
		}
		if ur.HasRedo() {
			b.cancelSelection()
			b.updateCursor(ur.Redo())
			b.noKeyboard = false
			b.reveal = true
		}
	})
)

// isWordRune reports whether r is a part of a word. A combining mark stays with its letter.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) }

var clipboard clipb.Clipboard = new(clipb.System)

// PasteText inserts the text at the cursor, replacing the selection.
// The line breaks may be "\r\n" or "\r": Windows clipboard uses the former,
// and terminals send the latter in a bracketed paste.
type PasteText string

// normalizeNewLines replaces the "\r\n" and "\r" line breaks with "\n".
func normalizeNewLines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func (pt PasteText) DoOnBuffer(b *Buffer, prefs RenderPrefs) {
	if !b.canEdit() {
		return
	}
	b.MutateAsGroup(func(m content.Mutable) {
		if b.HasSelection() {
			// The pasted text replaces the selection.
			DeleteSelection.DoOnBuffer(b, prefs)
		}
		b.cancelSelection()
		b.cursorAfterInsert(content.InsertText(m, b.c(), normalizeNewLines(string(pt))))
	})
}

// saveContent stores the content in a file. Tests may replace it to limit where files are written.
var saveContent = content.Save

// Save stores the buffer content in the destination path, formatting it first
// with the extensions implementing Formatter.
type Save struct {
	DstPath string
}

func (s *Save) DoOnBuffer(buf *Buffer, prefs RenderPrefs) {
	if s.DstPath == "" {
		return
	}
	if f, ok := FindExtData[Formatter](buf); ok {
		f.Format(prefs)
	}
	fp, err := saveContent(buf.Content, s.DstPath)
	if err == nil {
		buf.dirty = false
		if samePath(s.DstPath, buf.Path) {
			buf.srcFingerprint = fp
		}
	}
	// TODO: Visualize the error.
}

type CommandFunc func(e *Editor)

func (f CommandFunc) DoOnEditor(e *Editor) { f(e) }

var (
	commandQuit          = CommandFunc(func(e *Editor) { e.quitRequested = true })
	commandRequestRender = CommandFunc(func(e *Editor) { e.renderRequested = true })

	// commandQuitAll closes all the buffers, ending the loop.
	commandQuitAll = CommandFunc(func(e *Editor) {
		for len(e.bufs) > 1 {
			e.pop()
		}
		e.quitRequested = true
	})
)

type SwitchMode Mode

func (s SwitchMode) DoOnBuffer(buf *Buffer, _ RenderPrefs) {
	if Mode(s) == ModeInsert && !buf.canEdit() {
		return
	}
	buf.setMode(Mode(s))
}
