package editor

import (
	"bufio"
	"context"
	"errors"
	"io"
	"path/filepath"
	"time"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/observe"
	"rmazur.io/chernetka/internal/editor/input"
)

func (e *Editor) readAndHandleInput(ctx context.Context, terminal *bufio.Reader) {
	var (
		inBuf   [64]byte
		pending []byte // an incomplete sequence at the end of the previous read
		in      = &countingReader{r: terminal}
	)
	for ctx.Err() == nil {
		n, err := in.Read(inBuf[:])
		if err != nil {
			e.handleInputError(err)
			break
		}
		data := append(pending, inBuf[:n]...)
		// An Esc at the end may start a sequence split by the read: it's the Esc key
		// only if nothing else is read from the terminal with it.
		for len(data) > 0 && data[len(data)-1] == escByte && terminal.Buffered() > 0 {
			if n, err = in.Read(inBuf[:1]); n > 0 {
				data = append(data, inBuf[0])
			}
			if err != nil {
				break
			}
		}
		if err != nil {
			e.handleInputError(err)
			break
		}
		if debugInput {
			e.Logf("input: %v", data)
		}
		pending, err = e.sendInput(data, in)
		if err != nil {
			e.handleInputError(err)
			break
		}
		e.inputSent.Store(in.n)
		if len(pending) > maxPendingInput {
			e.Logf("dropping unknown input: %v", pending)
			pending = nil
		}
	}
}

// countingReader counts the bytes read from r.
type countingReader struct {
	r io.Reader
	n int64
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	cr.n += int64(n)
	return n, err
}

const (
	// maxPendingInput limits the incomplete sequence kept until the next read.
	maxPendingInput = 256

	escByte = 0x1b
)

// sendInput sends the keys, mouse events, and pastes read from the terminal to the editor loop.
// It returns the incomplete sequence at the end of the input to be completed by the next read.
// A paste is read until its end from in, and the input read after it is handled too.
func (e *Editor) sendInput(data []byte, in io.Reader) (rest []byte, err error) {
	for len(data) > 0 {
		keys, n := input.Keys(data)
		if len(keys) > 0 {
			e.Send(CommandFunc(func(e *Editor) { e.handleKeys(keys) }))
		}
		data = data[n:]
		if len(data) == 0 {
			break
		}

		// The keys stopped before a mouse event, a paste, or an incomplete sequence.
		if input.IsMouseInput(data) {
			mouse, n, err := input.ReadMouse(data)
			if errors.Is(err, input.ErrIncomplete) {
				return data, nil
			}
			if err != nil {
				e.Logf("dropping bad mouse input %v: %s", data, err)
				return nil, nil
			}
			e.Send(CommandFunc(func(e *Editor) { e.handleMouse(mouse) }))
			data = data[n:]
			continue
		}
		pasted, after, detected, err := input.ConsumeClipboardPaste(data, in)
		if err != nil {
			return nil, err
		}
		if detected {
			if pasted != "" {
				e.SendBufferCmd(PasteText(pasted))
			}
			data = after
			continue
		}
		return data, nil // Incomplete.
	}
	return nil, nil
}

func (e *Editor) handleInputError(err error) {
	e.Logf("input error, quitting: %s", err)
	e.Send(commandQuitAll)
}

// handleKeys handles the keys read at once. The keys after the one quitting the buffer are ignored.
func (e *Editor) handleKeys(keys []input.Key) {
	for _, k := range keys {
		if debugInput {
			e.Logf("key: %s", k)
		}
		if e.Top() == nil {
			return
		}
		if e.handleKey(k) {
			commandQuit(e)
			return
		}
	}
	e.renderRequested = true
}

func (e *Editor) handleMouse(data input.Mouse) {
	event := e.transformInput(data)
	if debugInput {
		e.Logf("mouse: %s", event)
	}

	buf := e.Top()
	if buf == nil || e.statusMouse(event) || e.toolMouse(event) {
		return
	}
	buf.noKeyboard = true

	if !event.Mod.HasMotion() {
		e.stopDragScroll() // Any press or release ends the drag.
	}

	switch event.eventType {
	case mouseEventTypeScroll:
		dir := event.Mod.SrollDirection(event.Mouse)
		e.execBufferCmd(Scroll(dir))

	case mouseEventTypeDragStart:
		if buf.CheckContentCoordinates(event.Y-1, event.X-1) {
			e.execBufferCmd(StartTextSelection)
		}
		e.renderRequested = true

	case mouseEventTypeDragEnd:
		e.execBufferCmd(StopTextSelection)

	case mouseEventTypeDoubleClick:
		if buf.engageOnDoubleClick && e.maybeEngage(buf) {
			e.renderRequested = true
			e.handleAfterEdit(buf)
			return
		}
		e.execBufferCmd(SelectWord)

	case mouseEventTypeTripleClick:
		e.execBufferCmd(SelectLine)

	case mouseEventTypeRaw:
		overContent := buf.CheckContentCoordinates(event.Y-1, event.X-1)
		if e.ensureMouseTextShape(overContent) {
			e.renderRequested = true
		}
		// Some terminals on macOS report Ctrl+click as a right click with Ctrl.
		ctrlClick := event.Pressed && event.Mod.HasCtrl() && !event.Mod.HasMotion() &&
			(event.Button == input.MouseButtonLeft || event.Button == input.MouseButtonRight)
		if !ctrlClick && (event.Button != input.MouseButtonLeft || !event.Pressed) {
			return
		}

		e.focusTool(false)
		if buf.selecting && event.Mod.HasMotion() {
			e.dragSelect(buf, data)
			return
		}

		shiftClick := !ctrlClick && event.Mod.HasShift() && !event.Mod.HasMotion()
		if shiftClick {
			e.execBufferCmd(StartTextSelection) // Anchored at the cursor before it moves.
		}
		buf.updateCursor(buf.screenToContentPosition(data.Y-1, data.X-1, e.rPrefs.TabSize))
		switch {
		case shiftClick:
			e.execBufferCmd(StopTextSelection)
		case !buf.selecting:
			buf.sel = nil
		}
		e.renderRequested = true
		if ctrlClick && overContent {
			e.goToDefinition(buf)
		}
	}

}

// dragSelect extends the selection being dragged to the mouse position m. Dragging over the line
// numbers or below the text still selects the closest content. Past the bottom edge of the buffer
// (over the status bar or out of the terminal), or at its top row, the text scrolls, and it keeps
// scrolling while the mouse stays there. The top row is the edge since the buffer is at the top of
// the screen, and the terminals don't report the positions above it.
func (e *Editor) dragSelect(buf *Buffer, m input.Mouse) {
	row := m.Y - 1 - buf.y
	var scroll int // lines to scroll, faster the further the mouse is past the edge
	switch {
	case row <= 0 && buf.offset > 0:
		scroll = row - 1
	case row >= buf.h && buf.offset < buf.Content.Len()-buf.h:
		scroll = row - buf.h + 1
	}
	if scroll != 0 {
		buf.offset = max(0, min(buf.offset+scroll, buf.Content.Len()-buf.h))
		row = max(0, min(row, buf.h-1))
	}
	buf.updateCursor(buf.screenToContentPosition(row, m.X-1, e.rPrefs.TabSize))
	buf.sel[len(buf.sel)-1].End = buf.c()
	e.renderRequested = true

	if scroll == 0 {
		e.stopDragScroll()
		return
	}
	e.dragScrollMouse = m
	if !e.dragScrolling {
		e.dragScrolling = true
		e.dragScrollGen++
		e.scheduleDragScroll(buf)
	}
}

// scheduleDragScroll queues the next drag scroll tick, which repeats the last dragged position
// unless the drag scrolling is stopped by then.
func (e *Editor) scheduleDragScroll(buf *Buffer) {
	gen := e.dragScrollGen
	tick := CommandFunc(func(e *Editor) {
		active := func() bool { return e.dragScrolling && gen == e.dragScrollGen }
		if !active() {
			return
		}
		if !e.isDragging || !buf.selecting || e.Top() != buf {
			e.stopDragScroll()
			return
		}
		e.dragSelect(buf, e.dragScrollMouse)
		if active() {
			e.scheduleDragScroll(buf)
		}
	})
	e.dragScrollTimer = time.AfterFunc(mouseDragScrollInterval, func() { e.Send(tick) })
}

// stopDragScroll stops scrolling the text while the selection is dragged past the buffer edge.
func (e *Editor) stopDragScroll() {
	if !e.dragScrolling {
		return
	}
	e.dragScrolling = false
	e.dragScrollTimer.Stop()
}

// goToDefinition moves the cursor to the definition of the symbol under it
// if an extension can find it.
func (e *Editor) goToDefinition(buf *Buffer) {
	if f, ok := FindExtData[DefinitionFinder](buf); ok {
		f.FindDefinition(e, buf.c())
	}
}

// findReferences lists the uses of the symbol under the cursor in the tool buffer
// if an extension can find them.
func (e *Editor) findReferences(buf *Buffer) {
	if f, ok := FindExtData[ReferencesFinder](buf); ok {
		f.FindReferences(e, buf.c())
	}
}

// findCallers lists the calls of the function under the cursor in the tool buffer
// if an extension can find them.
func (e *Editor) findCallers(buf *Buffer) {
	if f, ok := FindExtData[CallersFinder](buf); ok {
		f.FindCallers(e, buf.c())
	}
}

func (e *Editor) handleKey(k input.Key) (quit bool) {
	buf := e.Top()
	// Any key may edit the buffer: the extensions are notified about it once.
	defer e.handleAfterEdit(buf)

	// The focus changes, reported by the terminal as keys.
	switch k {
	// Save the changes when the terminal loses focus, so the file system is in sync
	// for the tools used outside the editor.
	case input.Of(input.FocusOut):
		e.saveTop()
		return false
	// Getting the focus back is not typing: the text stays where it was scrolled to while
	// the terminal was in the background, even if the cursor is out of the screen.
	// A click that brings the focus moves the cursor to the clicked position, and the next
	// key moves the cursor as usual, scrolling to it.
	case input.Of(input.FocusIn):
		buf.noKeyboard = true
		return false
	}
	// The cursor moved by the keys is revealed. The flag is also reset after rendering,
	// but the mouse input that does not render, like a button release ending every click,
	// leaves it set until the next frame, and so does the input handled within one frame.
	buf.noKeyboard = false

	// The keys working in any mode.
	switch k {
	case input.Ctrl('q'):
		e.exitRequested = !e.Top().dirty
		return false

	case input.Ctrl('s'):
		e.execBufferCmd(&Save{buf.Path})
		return false

	// Re-run the last engaged line action.
	case input.Ctrl('r'):
		if e.lastAction.action != nil {
			e.engage(e.lastAction.buf, e.lastAction.action)
		}
		return false

	// Show the file picker. The picker itself selects the next match with it.
	case input.Ctrl('o'):
		if !prompting[*quickOpen](e) {
			e.openCmdLine(buf, cmdPrefixQuickOpen, newExPrompt)
			return false
		}

	// Start typing the path of a new file.
	case input.Ctrl('n'):
		if !prompting[*newFilePrompt](e) {
			e.openCmdLine(buf, cmdPrefixNewFile, newExPrompt)
		}
		return false

	// Open the command line to type the line number to go to.
	case input.Ctrl('l'):
		e.openCmdLine(buf, "", newExPrompt)
		return false

	// Start the search. The search itself moves to the next match with it.
	case input.Ctrl('f'):
		if !prompting[*searchPrompt](e) {
			e.startSearch(buf)
			return false
		}

	// Search the project files.
	case input.Ctrl('g'):
		if !prompting[*grepPrompt](e) {
			e.startProjectSearch(buf)
		}
		return false

	// Show the changes of the current file.
	case input.Ctrl('d'):
		e.showDiff(buf)
		return false

	// The tool buffer: switch the focus, or go to the next or the previous item.
	case input.Ctrl('j'):
		e.toggleTool()
		return false
	case input.Move(input.CursorArrowDown, input.ModAlt):
		e.toolStep(1)
		return false
	case input.Move(input.CursorArrowUp, input.ModAlt):
		e.toolStep(-1)
		return false

	// Expand the selection to the enclosing structure element.
	// Not while the command line is open: the buffer is not being edited then.
	case input.Ctrl('w'):
		if e.status.cmd == nil {
			e.execBufferCmd(ExpandSelection)
			return false
		}

	// Undo/redo.
	case input.Ctrl('z'):
		e.execBufferCmd(Undo)
		return false
	case input.CtrlShift('z'):
		e.execBufferCmd(Redo)
		return false

	// Clipboard, also with the Insert and Delete keys like on Windows.
	case input.Ctrl('c'), input.Key{Special: input.Insert, Mod: input.ModCtrl}:
		e.execBufferCmd(ClipboardCopy)
		return false
	case input.Ctrl('v'), input.Key{Special: input.Insert, Mod: input.ModShift}:
		e.execBufferCmd(ClipboardPaste)
		return false
	case input.Ctrl('x'), input.Key{Special: input.Delete, Mod: input.ModShift}:
		e.execBufferCmd(ClipboardCut)
		return false

	// Navigation back and forward.
	case input.Move(input.CursorArrowLeft, input.ModAlt|input.ModCtrl):
		e.navigateHistory(false)
		return false
	case input.Move(input.CursorArrowRight, input.ModAlt|input.ModCtrl):
		e.navigateHistory(true)
		return false
	}

	if e.status.cmd != nil {
		return e.cmdLineInput(k)
	}
	if e.tool.focused {
		e.toolInput(k)
		return false
	}

	if e.extHandleKey(buf, k) {
		return false
	}

	switch buf.mode {
	case ModeReview:
		// Open the command line.
		switch k {
		case input.Rune(':'):
			e.openCmdLine(buf, "", newExPrompt)
			return false
		case input.Rune('/'):
			e.startSearch(buf)
			return false
		case input.Of(input.Enter):
			if fired := e.maybeEngage(buf); fired {
				return false
			}
		// Code navigation: the definition, the references and the callers of the
		// symbol under the cursor, and the problems found in the open files.
		case input.Rune('d'):
			e.goToDefinition(buf)
			return false
		case input.Rune('r'):
			e.findReferences(buf)
			return false
		case input.Rune('c'):
			e.findCallers(buf)
			return false
		case input.Rune('e'):
			e.showProblems()
			return false
		}
		quit = reviewInput(buf, k, &e.rPrefs)
		return

	case ModeInsert:
		if !e.extHandleInsert(buf, k) {
			insertInput(buf, k, &e.rPrefs)
		}
		return false

	default:
		return false
	}
}

func (e *Editor) extHandleKey(buf *Buffer, k input.Key) bool {
	// TODO: reconsider if key handlers should be kept in a dedicated/smaller list.
	for _, ext := range e.x {
		if h, ok := ext.(KeyHandler); ok && h.HandleKey(e, buf, k) {
			return true
		}
	}
	return false
}

func (e *Editor) maybeEngage(buf *Buffer) bool {
	if action := buf.lineAction(buf.c().Line); action != nil {
		e.engage(buf, action)
		if _, single := action.(content.LineActionSingleShot); !single {
			e.lastAction = bufferAction{buf: buf, action: action}
		}
		return true
	}
	return false
}

// engage saves the changes of the top buffer and runs the action of a line in buf: the actions
// may work with the files rather than the buffers, for example, running a program.
func (e *Editor) engage(buf *Buffer, action content.LineAction) {
	e.saveTop()
	action.Engage()
}

// showDiff saves the changes in buf and passes its file to the ShowDiff hook.
// Buffers without a file (scratch, piped content, directories) are ignored.
func (e *Editor) showDiff(buf *Buffer) {
	if e.ShowDiff == nil || buf.Path == "" {
		return
	}
	if _, isDir := buf.Content.(*observe.FsContent); isDir {
		return // Its path is only a display name.
	}
	e.saveTop() // The diff is taken from the saved file.
	path := buf.Path
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	e.ShowDiff(path)
}

func (e *Editor) extHandleInsert(buf *Buffer, k input.Key) (handled bool) {
	for _, ext := range e.x {
		if h, ok := ext.(InsertKeyHandler); ok && h.HandleInsertKey(buf, k) {
			return true
		}
	}
	return false
}
