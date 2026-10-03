package editor

import (
	"bufio"
	"context"
	"io"
	"slices"
	"time"

	"rmazur.io/chernetka/internal/vt"
	"rmazur.io/chernetka/internal/vt/escape"
)

func (e *Editor) Run(t vt.Terminal) {
	start := time.Now()
	defer func() {
		e.Logf("session done %s", time.Since(start))
		close(e.loopDone())
		e.stopProjectSearch()
		for _, ext := range e.x {
			if c, ok := ext.(io.Closer); ok {
				_ = c.Close()
			}
		}
		e.stopWatching()
	}()

	e.term = t
	configureTerminal(t)
	defer e.CloseAndLog(t, "term")

	e.rPrefs = newRenderPrefs()

	if e.cmdChannel == nil {
		e.cmdChannel = make(chan Command, 1)
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	go e.readAndHandleInput(ctx, bufio.NewReader(t))
	go e.handleWindowChange(ctx, t.WindowSizeChanges())

	out := bufio.NewWriter(t)

	e.renderRequested = true
	for !e.exitRequested {
		// Close the current buffer if necessary.
		if e.quitRequested {
			if e.pop() {
				break // All done.
			}
			e.quitRequested = false
			e.renderRequested = true
		}

		// Render.
		if e.renderRequested {
			e.render(out)
			e.renderRequested = false
		}

		// Handle commands, including input.
		e.processCommands(time.Now())
	}
}

// processCommands runs the commands as they come until the render delay since lastRenderTime
// passes, or until a quit is requested. With renderEachCommand, it waits for a single command
// and runs it, so the loop renders after each command in the same order every time.
func (e *Editor) processCommands(lastRenderTime time.Time) {
	if e.renderEachCommand {
		(<-e.cmdChannel).DoOnEditor(e)
		return
	}

	const renderDelay = 10 * time.Millisecond

	// Waiting for the commands instead of sleeping keeps the input flowing: the queue has
	// a single slot, and the input reader blocks until the loop takes the queued command.
	// The timer is reused, so the loop does not allocate a new one for every render.
	delay := renderDelay - time.Since(lastRenderTime)
	if e.renderTimer == nil {
		e.renderTimer = time.NewTimer(delay)
	} else {
		e.renderTimer.Reset(delay)
	}
	for !e.quitRequested {
		select {
		case cmd := <-e.cmdChannel:
			cmd.DoOnEditor(e)
		case <-e.renderTimer.C:
			return
		}
	}
}

func (e *Editor) render(out *bufio.Writer) {
	topBuf := e.Top()
	if topBuf == nil {
		return
	}
	defer func() { _ = out.Flush() }()

	resetSyncOutput := escape.SyncOutput(out)
	defer resetSyncOutput.Undo()

	active := e.active()
	hideCursorReset := escape.HideCursor(out, active.mode == ModeInsert || e.status.cmd != nil)
	defer hideCursorReset.Undo()

	// The layout needs the status bar height.
	e.status.buf = topBuf

	for _, buf := range e.layout() {
		buf.clampCursor(e.rPrefs.TabSize)
		escape.SetCursorPosition(out, buf.y+1, 1)
		buf.Render(out, &e.rPrefs)
		buf.noKeyboard = false
	}

	escape.SetCursorPosition(out, topBuf.y+topBuf.h+1, 1)
	e.status.Render(out)
	if e.toolBuf != nil {
		e.renderToolHeader(out)
	}

	if e.status.cmd != nil {
		e.status.RenderCursorPosition(out)
	} else {
		active.RenderCursorPosition(out, &e.rPrefs)
	}

	e.mouseHandler.render(out)
}

func configureTerminal(t vt.Terminal) {
	t.Configure(
		escape.EnableAlternativeBuffer,
		escape.DisableLineWrapping,
		escape.EnableBracketedPasteMode,
		escape.EnableMouse,
		escape.EnableFocusReporting,
		escape.EnableKittyKeyboard,
		escape.EnableGraphemeClusters,
	)
}

// handleWindowChange reads signals typically wired to SIGWINCH and propagates a layout request.
// It ensures these signals are propagated at most every 10ms.
func (e *Editor) handleWindowChange(ctx context.Context, s <-chan struct{}) {
	const maxFrequency = 10 * time.Millisecond
	var (
		lastTime  time.Time
		timerChan <-chan time.Time
		timer     *time.Timer // created on the first use: Reset panics on a zero Timer
	)
	for {
		select {
		case _, ok := <-s:
			if !ok {
				return
			}
			if time.Since(lastTime) > maxFrequency {
				lastTime = time.Now()
				e.Send(commandRequestRender)
			} else if timerChan == nil {
				if timer == nil {
					timer = time.NewTimer(maxFrequency)
				} else {
					timer.Reset(maxFrequency)
				}
				timerChan = timer.C
			}

		case <-timerChan:
			e.Send(commandRequestRender)
			timerChan = nil

		case <-ctx.Done():
			return
		}
	}
}

func (e *Editor) RequestRender() {
	e.renderRequested = true
}

// layout returns the buffers to render, configuring their dimensions.
// The slice is reused by the next layout.
func (e *Editor) layout() []*Buffer {
	e.lState.editor = e
	return e.lState.Pass()
}

type layoutState struct {
	editor *Editor
	lBufs  [2]*Buffer
}

func (lps *layoutState) resolveWindowSize() (w int, h int) {
	if lps.editor.term == nil {
		return 80, 40 // Tests only.
	}
	size, err := lps.editor.term.Size()
	if err != nil || (size.Cols == 0 && size.Rows == 0) {
		return 80, 42 // TODO: Resolve window size issues on Windows.
	}
	return size.Cols, size.Rows
}

// Pass returns the buffers to render, the top one first. The slice is reused by the next pass.
func (lps *layoutState) Pass() []*Buffer {
	w, h := lps.resolveWindowSize()

	res := lps.lBufs[:0]
	availableHeight := func() int {
		rh := h - lps.editor.status.Height()
		if rh <= 0 {
			return 0
		}
		for i := range res {
			rh -= res[i].h
		}
		return max(rh, 0)
	}

	// The height is resolved before the buffer is added to res: its h is from the previous pass.
	if buf := lps.editor.toolBuf; buf != nil {
		buf.w = w
		buf.h = max(min(availableHeight()/4-toolHeaderHeight, maxToolHeight, buf.Content.Len()), 1)
		res = append(res, buf)
	}
	if buf := lps.editor.Top(); buf != nil {
		buf.w = w
		buf.h = availableHeight()
		buf.y = 0
		res = append(res, buf)

		// The tool buffer is at the bottom, below the status bar of the top buffer and its title.
		if tb := lps.editor.toolBuf; tb != nil {
			buf.h = max(buf.h-toolHeaderHeight, 0)
			tb.y = buf.h + lps.editor.status.Height() + toolHeaderHeight
		}
	}

	// The top buffer goes first.
	slices.Reverse(res)
	return res
}
