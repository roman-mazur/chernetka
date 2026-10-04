package editor

import (
	"fmt"
	"io"
	"strconv"
	"unicode/utf8"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/editor/input"
	"rmazur.io/chernetka/internal/editor/navigation"
	"rmazur.io/chernetka/internal/vt/escape"
)

// Location points to a position in a file.
type Location struct {
	Path string
	Pos  content.Position
}

// ToolItem is a line of a ToolList.
type ToolItem struct {
	// Location is where the item leads. An item without a Path is not a location,
	// like a header of a group of items.
	Location
	// Text describes the item, like the matched line. The location is shown before it.
	Text string
}

// ToolList is a list of results, like the project search matches or the references
// of a symbol. It's shown in the tool buffer below the active buffer, and Enter on an
// item goes to its location.
//
// ToolList is a Command: extensions send it to the loop to show their results.
// Sending the same list again shows its updated items keeping the selected one,
// so the results can be shown as they are found.
type ToolList struct {
	Title string
	Items []ToolItem
	// KeepFocus leaves the keyboard focus on the active buffer instead of moving it to the list.
	KeepFocus bool
}

func (tl *ToolList) DoOnEditor(e *Editor) { e.showTool(tl) }

// toolView is the state of the tool buffer.
type toolView struct {
	list    *ToolList // the list shown last, kept when it's closed to show it again
	buf     *Buffer
	focused bool // the keys go to the tool buffer rather than the top one
}

const (
	maxToolHeight    = 7 // rows of the tool buffer content
	toolHeaderHeight = 1 // the title row above the tool buffer content
)

// showTool shows the list in the tool buffer, replacing the previous list.
// The selected item is kept if the list is updated.
func (e *Editor) showTool(tl *ToolList) {
	e.renderRequested = true
	prev := e.tool.buf
	text, hl := toolContent(e.root(), tl.Items)
	buf := &Buffer{
		Content:         text,
		hideLineNumbers: true,
		hideLineActions: true,
	}
	buf.ext.extend("tool", hl)
	if prev != nil && e.tool.list == tl {
		buf.updateCursor(prev.c())
		buf.offset, buf.h = prev.offset, prev.h
	} else {
		buf.updateCursor(content.Position{Line: firstLocation(tl.Items)})
	}
	e.tool.list, e.tool.buf, e.toolBuf = tl, buf, buf
	if !tl.KeepFocus {
		e.focusTool(true)
	}
}

// refreshTool shows the updated items of the list like showTool, but the tool buffer
// stays closed if the user closed it: the list is shown again with Ctrl+J.
func (e *Editor) refreshTool(tl *ToolList) {
	closed := e.toolBuf == nil
	e.showTool(tl)
	if closed {
		e.toolBuf = nil
	}
}

// firstLocation returns the index of the first item with a location, or 0 if there's none.
func firstLocation(items []ToolItem) int {
	for i := range items {
		if items[i].Path != "" {
			return i
		}
	}
	return 0
}

// toolContent formats the items as the lines of the tool buffer: "path:line: text".
// The paths in the root are relative to it.
func toolContent(root string, items []ToolItem) (readOnlyText, *toolHighlight) {
	lines := make(readOnlyText, len(items))
	hl := &toolHighlight{prefixLen: make([]int, len(items))}
	for i, it := range items {
		prefix := toolLocationPrefix(root, it)
		lines[i] = content.TextLine(prefix + it.Text)
		hl.prefixLen[i] = len(prefix)
		if it.Path == "" {
			hl.prefixLen[i] = -1
		}
	}
	return lines, hl
}

// toolLocationPrefix returns the location shown before the item text, empty without one.
func toolLocationPrefix(root string, it ToolItem) string {
	if it.Path == "" {
		return ""
	}
	return displayPath(root, it.Path) + ":" + strconv.Itoa(it.Pos.Line+1) + ": "
}

// readOnlyText is text that cannot be edited in the buffer.
type readOnlyText []content.Line

func (rt readOnlyText) Lines() []content.Line { return rt }
func (rt readOnlyText) Len() int              { return len(rt) }

// toolHighlight dims the locations of the items and emphasizes the headers.
type toolHighlight struct {
	prefixLen []int // the length of the location of every item, -1 for a header
}

func (th *toolHighlight) SyntaxSpans(lineNumber int, line string) []SyntaxSpan {
	if lineNumber >= len(th.prefixLen) || line == "" {
		return nil
	}
	switch n := th.prefixLen[lineNumber]; {
	case n < 0:
		return []SyntaxSpan{{LineNumber: lineNumber, End: len(line), TokenType: code.TtHeading}}
	case n > 0:
		return []SyntaxSpan{{LineNumber: lineNumber, End: min(n, len(line)), TokenType: code.TtComment}}
	}
	return nil
}

// active returns the buffer the keys go to: the tool buffer if it's focused, or the top one.
func (e *Editor) active() *Buffer {
	if e.tool.focused && e.toolBuf != nil {
		return e.toolBuf
	}
	return e.Top()
}

// focusTool moves the keyboard focus to the tool buffer or back to the top buffer.
func (e *Editor) focusTool(focus bool) {
	e.tool.focused = focus && e.toolBuf != nil
	e.renderRequested = true
}

// closeTool hides the tool buffer. Its list can be shown again with Ctrl+J.
func (e *Editor) closeTool() {
	e.toolBuf = nil
	e.focusTool(false)
}

// toggleTool moves the focus between the top buffer and the tool buffer,
// showing the last list again if it was closed.
func (e *Editor) toggleTool() {
	switch {
	case e.toolBuf != nil:
		e.focusTool(!e.tool.focused)
	case e.tool.buf != nil:
		e.toolBuf = e.tool.buf
		e.focusTool(true)
	}
}

// toolStep selects the next (d > 0) or previous (d < 0) item with a location
// and goes to it. The focus stays where it is. The closed list is shown again.
func (e *Editor) toolStep(d int) {
	buf := e.tool.buf
	if buf == nil {
		return
	}
	e.toolBuf = buf
	items := e.tool.list.Items
	for i := buf.c().Line + d; 0 <= i && i < len(items); i += d {
		if items[i].Path != "" {
			buf.updateCursor(content.Position{Line: i})
			e.goToToolItem(i)
			return
		}
	}
}

// goToToolItem goes to the location of the item with index i if it has one.
func (e *Editor) goToToolItem(i int) bool {
	items := e.tool.list.Items
	if i < 0 || i >= len(items) || items[i].Path == "" {
		return false
	}
	focused := e.tool.focused
	(&GoTo{Location: navigation.Location{Path: items[i].Path, Position: items[i].Pos}}).DoOnEditor(e)
	e.tool.focused = focused
	return true
}

// openToolItem goes to the location of the item with index i moving the focus to its file.
// The list keeps the focus if the file is shown elsewhere, see Editor.GoToPath.
func (e *Editor) openToolItem(i int) {
	if !e.goToToolItem(i) {
		return
	}
	top := e.Top()
	e.focusTool(top == nil || !samePath(top.Path, e.tool.list.Items[i].Path))
}

// toolInput handles the keys while the tool buffer is focused. Enter goes to the selected
// location focusing its file, Esc and q close the list, the cursor keys select the items.
func (e *Editor) toolInput(k input.Key) {
	buf := e.toolBuf
	switch k {
	case input.Of(input.Enter):
		e.openToolItem(buf.c().Line)
		return
	case input.Of(input.Esc), input.Rune('q'):
		e.closeTool()
		return
	}
	switch {
	case buf.Content.Len() == 0:
		// Nothing to select in an empty list, like "no references".
	case k.Special == input.CursorMove:
		buf.handleCursor(k.Cursor, k.Mod, &e.rPrefs)
	case k.Special == input.Text && k.Mod == 0 && isToolMove(k.Rune):
		reviewCommand(buf, k.Rune, &e.rPrefs)
	}
}

// isToolMove reports whether the review mode command only moves the cursor:
// the other ones don't apply to the list.
func isToolMove(r rune) bool {
	switch r {
	case 'j', 'k', 'h', 'l', '0', '$', 'g', 'G', ' ', 'b':
		return true
	}
	return false
}

// toolMouse handles the mouse events over the tool buffer: a click selects an item
// focusing the list, a double click goes to its location, the wheel scrolls the list.
// It reports whether the event is over the tool buffer.
func (e *Editor) toolMouse(event mouseEvent) bool {
	buf := e.toolBuf
	if buf == nil || event.Mod.HasMotion() {
		return false
	}
	row := event.Y - 1 - buf.y
	if row < -toolHeaderHeight || row >= buf.h {
		return false
	}
	switch event.eventType {
	case mouseEventTypeScroll:
		dir := event.Mod.SrollDirection(event.Mouse)
		Scroll(dir).DoOnBuffer(buf, e.rPrefs)
	case mouseEventTypeDoubleClick:
		e.openToolItem(buf.c().Line)
	case mouseEventTypeRaw:
		if event.Pressed && event.Button == input.MouseButtonLeft && row >= 0 {
			buf.noKeyboard = true
			buf.updateCursor(buf.screenToContentPosition(row, event.X-1, e.rPrefs.TabSize))
			e.focusTool(true)
		}
	default:
		return false
	}
	e.renderRequested = true
	return true
}

// renderToolHeader prints the title row of the tool buffer with the number of the selected item.
func (e *Editor) renderToolHeader(out io.Writer) {
	buf, tl := e.toolBuf, e.tool.list
	var n, sel int
	for i := range tl.Items {
		if tl.Items[i].Path != "" {
			n++
			if i <= buf.c().Line {
				sel = n
			}
		}
	}
	info := fmt.Sprintf("%d/%d", sel, n)
	if !e.tool.focused {
		info = "Ctrl+J  " + info
	}
	title := " " + shortenText(tl.Title, max(buf.w-utf8.RuneCountInString(info)-4, 0))
	escape.SetCursorPosition(out, buf.y, 1)
	renderCmdline(out, buf.w, title, info)
}
