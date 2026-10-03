package editor

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/content/symbol"
	"rmazur.io/chernetka/internal/editor/input"
	"rmazur.io/chernetka/internal/vt/escape"
)

// StatusBar shows the state of the buffer below its content. The command line
// is shown in its place while a command, a file to open, or a search pattern is typed.
type StatusBar struct {
	buf *Buffer  // the buffer to show the state of
	cmd *cmdLine // the command line, if it's open

	projectFiles []string // files in the project root, listed when the picker was shown last time

	pathFrom, pathTo int    // the screen columns the path is rendered at, to click it
	note             string // a short message shown after the path, like "copied"
	noteID           int    // identifies the note to clear it after a while
}

// Height returns the number of rows the status bar takes. It's rendered right below
// the buffer content, and its width is the buffer width.
func (s *StatusBar) Height() int {
	if c := s.cmdLine(); c != nil {
		return c.prompt.height(s.buf.w)
	}
	return 1
}

// cmdLine returns the command line if it's open for the buffer.
func (s *StatusBar) cmdLine() *cmdLine {
	if s.cmd != nil && s.cmd.buf == s.buf {
		return s.cmd
	}
	return nil
}

// RenderCursorPosition places the cursor at the end of the command line.
func (s *StatusBar) RenderCursorPosition(out io.Writer) {
	var col int
	if c := s.cmdLine(); c != nil {
		col = symbol.DisplayWidth(c.prompt.prefix(), symbol.NoTabExpansion) + symbol.DisplayWidth(c.text, symbol.NoTabExpansion)
	}
	escape.SetCursorPosition(out, s.buf.y+s.buf.h+s.Height(), col+1)
}

// Render prints the status bar into the provided output.
func (s *StatusBar) Render(out io.Writer) {
	// Set terminal title.
	if s.buf.Path != "" {
		escape.SetTermTitle(out, "che: ", filepath.Base(s.buf.Path))
	}

	if c := s.cmdLine(); c != nil {
		c.prompt.render(out, s.buf.w)
		return
	}

	restoreColors := escape.ReverseVideo(out)
	defer restoreColors.Undo()

	contentWidth := s.renderPrefix(out)
	prefixWidth := contentWidth
	suffix := ""
	if s.buf.dirty {
		suffix = " [*]"
	}
	if re := s.buf.search; re != nil {
		suffix += "  /" + re.String()
	}
	if s.note != "" {
		suffix += "  " + s.note
	}

	// The problems are aligned to the right, next to the cursor position.
	pos := fmt.Sprintf("%d:%d ", s.buf.c().Line+1, s.buf.c().Col+1)
	if problems := s.problems(); problems != "" {
		pos = problems + "  " + pos
	}

	contentWidth += s.measureWidth(suffix, pos)
	// Leave at least one space between the path and the cursor position.
	renderedPath := shortenPath(s.buf.Path, s.buf.w-contentWidth-1)
	pathWidth := s.measureWidth(renderedPath)
	s.pathFrom, s.pathTo = prefixWidth, prefixWidth+pathWidth
	contentWidth += pathWidth

	padding := max(s.buf.w-contentWidth, 0)

	_, _ = io.WriteString(out, renderedPath)
	_, _ = io.WriteString(out, suffix)
	_, _ = io.WriteString(out, strings.Repeat(" ", padding))
	_, _ = io.WriteString(out, pos)
}

func (s *StatusBar) renderPrefix(out io.Writer) (width int) {
	m := s.buf.mode.String()
	_, _ = io.WriteString(out, " ")
	_, _ = io.WriteString(out, m)
	_, _ = io.WriteString(out, "  ")
	return len(m) + 3
}

func (s *StatusBar) measureWidth(parts ...string) int {
	res := 0
	for _, part := range parts {
		res += symbol.DisplayWidth(part, symbol.NoTabExpansion)
	}
	return res
}

// problems summarizes the problems found in the buffer, like "E2 W1".
// It's empty if there are none.
func (s *StatusBar) problems() string {
	dp, ok := FindExtData[DiagnosticsProvider](s.buf)
	if !ok {
		return ""
	}
	var errs, warns int
	for _, d := range dp.Diagnostics() {
		if d.Severity == code.SeverityError {
			errs++
		} else {
			warns++
		}
	}
	var parts []string
	if errs > 0 {
		parts = append(parts, fmt.Sprintf("E%d", errs))
	}
	if warns > 0 {
		parts = append(parts, fmt.Sprintf("W%d", warns))
	}
	return strings.Join(parts, " ")
}

// noteDuration is how long a note is shown in the status bar.
const noteDuration = 2 * time.Second

// showNote shows the message in the status bar for a while.
func (e *Editor) showNote(msg string) {
	e.status.note = msg
	e.status.noteID++
	id := e.status.noteID
	e.renderRequested = true
	go func() {
		time.Sleep(noteDuration)
		e.Send(CommandFunc(func(e *Editor) {
			if e.status.noteID == id {
				e.status.note = ""
				e.renderRequested = true
			}
		}))
	}()
}

// statusMouse copies the path of the file when it's clicked in the status bar:
// the terminal cannot select it while the editor handles the mouse.
// It reports whether the event is handled.
func (e *Editor) statusMouse(event mouseEvent) bool {
	buf := e.Top()
	s := &e.status
	onPath := event.Y-1 == buf.y+buf.h && s.pathFrom <= event.X-1 && event.X-1 < s.pathTo
	if !onPath || s.cmd != nil || !buf.HoldsTextFile() || event.Mod.HasMotion() {
		return false
	}
	if event.eventType == mouseEventTypeRaw && event.Pressed && event.Button == input.MouseButtonLeft {
		clipboard.Write(displayPath(e.root(), buf.Path))
		e.showNote("copied")
	}
	return true
}
