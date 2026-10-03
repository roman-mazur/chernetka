// Package editor implements the internal state of a text editor.
package editor

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/change"
	"rmazur.io/chernetka/internal/content/observe"
	"rmazur.io/chernetka/internal/debugflags"
	"rmazur.io/chernetka/internal/editor/navigation"
	"rmazur.io/chernetka/internal/logger"
	"rmazur.io/chernetka/internal/vt"
)

// Mode represents the editor mode (review vs insert).
type Mode int

const (
	ModeReview Mode = iota
	ModeInsert
)

func (m Mode) String() string {
	switch m {
	case ModeReview:
		return "REVIEW"
	case ModeInsert:
		return "INSERT"
	default:
		return fmt.Sprintf("UNKNOWN_%d", int(m))
	}
}

// Editor represents the editor internal state.
type Editor struct {
	// Root is the project directory. Files to open are searched in it.
	// The current working directory is used if it's empty.
	Root string
	// OpenPath opens the file picked with the :e or :n command or jumped to with GoTo.
	// The file may not exist yet, see OpenFile.
	// The file is opened as a text buffer if it's not set.
	OpenPath func(path string)
	// GoToPath goes to the location elsewhere, like in the main editor process for the
	// directory browser, instead of GoTo opening the file in this editor. It reports whether
	// it went there: GoTo goes to the location in this editor otherwise. A list in the tool
	// buffer keeps the focus when its item is shown elsewhere.
	GoToPath func(loc Location) (ok bool)
	// ShowDiff shows the version control changes of the file at the absolute path.
	// Ctrl+D does nothing if it's not set.
	ShowDiff func(path string)

	logger.LogEmbed
	mouseHandler

	bufs    []*Buffer // stack of open buffers, the active one is the last
	status  StatusBar // shown below the top buffer
	toolBuf *Buffer   // buffer used by tooling, e.g. to visualize search results, nil if it's not shown
	tool    toolView  // the state of the tool buffer
	grep    projectSearch

	lState layoutState
	nav    navigation.History

	renderRequested bool
	cmdChannel      chan Command
	quitRequested   bool
	exitRequested   bool
	renderTimer     *time.Timer // fires when the loop stops waiting for the commands to render, see processCommands

	doneOnce sync.Once
	done     chan struct{} // closed when the loop is over, see loopDone

	term   vt.Terminal
	rPrefs RenderPrefs

	lastAction bufferAction // the last engaged line action, can be re-run

	x []Extension // extensions

	observer *observe.Observer // watches the files and directories of the buffers, started on the first use

	// For test harness.
	inputSent         atomic.Int64 // bytes of the terminal input sent to the loop
	renderEachCommand bool         // whether the loop renders after each command, without the render delay
}

type bufferAction struct {
	buf    *Buffer
	action content.LineAction
}

var debugInput = debugflags.IsEnabled("loginputs")

// Extend registers the extension. The extensions are kept in the order they are added, except
// the syntax highlighters (see SyntaxHighlighterExtension), which are kept before the others.
func (e *Editor) Extend(ext Extension) {
	if ext == nil {
		panic("nil extension")
	}

	type el interface {
		EmbeddedLogger() *logger.LogEmbed
	}
	if l, ok := ext.(el); ok {
		// Propagate the logger to the extension.
		le := l.EmbeddedLogger()
		*le = logger.Embed(logger.Prefix(e.Logf, ext.ID()+": "))
		le.LogDebug = e.LogDebug
	}

	if _, ok := ext.(SyntaxHighlighterExtension); ok {
		// After the syntax highlighters added before, and before the other extensions.
		i := slices.IndexFunc(e.x, func(x Extension) bool {
			_, highlights := x.(SyntaxHighlighterExtension)
			return !highlights
		})
		if i >= 0 {
			e.x = slices.Insert(e.x, i, ext)
			return
		}
	}

	e.x = append(e.x, ext)
}

// Send submits the command to a commands channel to be executed on the Editor's loop.
// The command is dropped if the loop is over: the extensions may be waiting for
// their goroutines sending the commands to finish while they are closed.
func (e *Editor) Send(cmd Command) {
	select {
	case e.cmdChannel <- cmd:
	case <-e.loopDone():
	}
}

// loopDone returns the channel closed when the editor loop is over.
func (e *Editor) loopDone() chan struct{} {
	e.doneOnce.Do(func() { e.done = make(chan struct{}) })
	return e.done
}

// SendBufferCmd queues a command changing the active buffer. The extensions
// are notified about the change like they are about the user edits.
func (e *Editor) SendBufferCmd(cmd BufferCommand) {
	e.Send(CommandFunc(func(e *Editor) { e.execBufferCmd(cmd) }))
}

func (e *Editor) execBufferCmd(cmd BufferCommand) {
	b := e.Top()
	if b == nil {
		return
	}
	cmd.DoOnBuffer(b, e.rPrefs)
	e.renderRequested = true

	e.handleAfterEdit(b)
}

// root returns the absolute path of the project directory.
func (e *Editor) root() string {
	root := e.Root
	if root == "" {
		root = "."
	}
	if abs, err := filepath.Abs(root); err == nil {
		return abs
	}
	return root
}

func (e *Editor) handleAfterEdit(buf *Buffer) {
	if buf.selecting {
		e.renderRequested = true
	}
	if !buf.resetMutated() {
		// No edits since the last time.
		return
	}

	changes := buf.history.ConsumeTrackedChanges(buf._mutator)
	e.notifeExtensions(buf, changes)
}

func (e *Editor) notifeExtensions(buf *Buffer, changes []change.Item) {
	for _, ext := range e.x {
		ext.AfterEdit(e, buf, changes)
	}
}

type RenderPrefs struct {
	TabSize int
}

func newRenderPrefs() RenderPrefs {
	return RenderPrefs{TabSize: 4}
}

func (rp *RenderPrefs) tabsScaleUp()   { rp.TabSize = min(rp.TabSize*2, 8) }
func (rp *RenderPrefs) tabsScaleDown() { rp.TabSize = max(rp.TabSize/2, 1) }
