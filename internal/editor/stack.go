package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path/filepath"
	"slices"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/observe"
	"rmazur.io/chernetka/internal/editor/navigation"
)

// OpenReader adds a new buffer to the Editor by reading the full content.
// If a buffer with the same path is open already, it's activated instead, and in is not read.
func (e *Editor) OpenReader(path string, in io.Reader) error {
	if e.findAndActivateBuffer(path) {
		return nil
	}

	data, fp, err := content.LoadFullText(in)
	if err != nil {
		return err
	}

	buf := &Buffer{
		Path:           path,
		Content:        &data,
		srcFingerprint: fp,
	}
	e.push(buf)
	return nil
}

func (e *Editor) prepareExt(b *Buffer) {
	b.ext = bufExtensions{}
	for _, ext := range e.x {
		b.ext.extend(ext.ID(), ext.MakeBufferData(e, b))
	}
}

func (e *Editor) navigateHistory(forward bool) {
	var l navigation.Location
	if forward {
		l = e.nav.MoveNext(bufferToLocation(e.Top()))
	} else {
		l = e.nav.MovePrev(bufferToLocation(e.Top()))
	}
	if l == navigation.Nowhere {
		return
	}
	(&GoTo{Location: l, SkipRecording: true}).DoOnEditor(e)
}

// OpenContent commands the editor to make a new Buffer with the provided content.
type OpenContent struct {
	Content content.Document
}

func (oc *OpenContent) DoOnEditor(e *Editor) { e.push(&Buffer{Content: oc.Content}) }

// OpenFile opens a file, waiting for it to be read.
// The buffer content is reloaded when the file is changed outside the editor.
// If the file does not exist, an empty buffer is started in the insert mode: the file is created
// when it's saved, together with its parent directories. It's reloaded if the file is created
// outside the editor.
type OpenFile struct {
	Path string
}

func (of *OpenFile) DoOnEditor(e *Editor) {
	e.renderRequested = true
	if e.findAndActivateBuffer(of.Path) {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	updates := e.fsObserver().File(ctx, of.Path, fileChangeDelay)
	first, ok := <-updates // The file is read, the next updates follow its changes.
	if !ok {
		cancel()
		return // The observer is closed: the editor is closing.
	}

	var buf *Buffer
	err := first.Error
	if errors.Is(err, fs.ErrNotExist) {
		err = checkCreatable(of.Path)
	}
	switch {
	case err == nil:
		doc := first.Doc.(content.Fingerprint)
		buf = &Buffer{Path: of.Path, Content: doc, srcFingerprint: doc.OriginFingerprint()}
	case errors.Is(err, fs.ErrNotExist):
		buf = NewScratchBuffer()
		buf.Path = of.Path
		buf.setMode(ModeInsert) // There is nothing to review yet.
	default:
		cancel()
		of.handleError(e, err)
		return
	}
	e.push(buf)
	e.watchFile(buf, updates, cancel)
}

// checkCreatable is called for a path that does not exist.
// It returns fs.ErrNotExist if the file can be created with its missing parent directories,
// or an error if the closest existing ancestor is not a directory.
// Unlike Unix, Windows reports a file in place of a parent directory as a missing path.
func checkCreatable(path string) error {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err == nil {
			if !info.IsDir() {
				return &fs.PathError{Op: "open", Path: path, Err: fmt.Errorf("%s is not a directory", dir)}
			}
			return fs.ErrNotExist
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if filepath.Dir(dir) == dir {
			return fs.ErrNotExist
		}
	}
}

func (of *OpenFile) handleError(e *Editor, err error) {
	e.push(&Buffer{
		Path:    of.Path,
		Content: &content.ErrorContent{Error: err},
	})
}

// open activates the buffer of the file at path, or opens the file with the OpenPath hook if it's set.
func (e *Editor) open(path string) {
	if e.findAndActivateBuffer(path) {
		return
	}
	if e.OpenPath != nil {
		e.OpenPath(path)
	} else {
		(&OpenFile{Path: path}).DoOnEditor(e)
	}
}

// GoTo opens the file at Path, unless it's open already, and moves the cursor to Position.
// If Position is not visible, it's scrolled to the upper third of the screen.
// The jump is recorded in the navigation history unless SkipRecording is set.
type GoTo struct {
	navigation.Location

	SkipRecording bool
}

func (g *GoTo) DoOnEditor(e *Editor) {
	e.renderRequested = true
	curLocation := bufferToLocation(e.Top())

	e.nav.EnableRecording(false)
	e.open(g.Path)
	e.nav.EnableRecording(true)

	buf := e.Top()
	if buf == nil || !samePath(buf.Path, g.Path) {
		return // Opened elsewhere, like an image.
	}
	buf.cancelSelection()
	buf.updateCursor(g.Position)
	buf.noKeyboard = false
	buf.reveal = true

	if !g.SkipRecording {
		e.nav.RecordJump(curLocation, bufferToLocation(buf))
	}
}

func bufferToLocation(buf *Buffer) navigation.Location {
	if buf == nil || !buf.HoldsTextFile() {
		return navigation.Nowhere
	}
	return navigation.Location{Path: buf.Path, Position: buf.c()}
}

// OpenDir adds a new buffer to the Editor by reading the directory content.
func (e *Editor) OpenDir(path string, open observe.OpenFile) {
	displayPath := path
	absPath, err := filepath.Abs(path)
	if err == nil {
		displayPath = filepath.Base(absPath)
	}

	ctx, cancel := context.WithCancel(context.Background())
	folder, changed := e.fsObserver().Dir(ctx, path, dirChangeDelay, open)
	buf := &Buffer{
		Path:    displayPath,
		Content: folder,

		hideLineNumbers:     true,
		hideLineActions:     true,
		engageOnDoubleClick: true,
	}
	e.push(buf)

	e.watchDir(buf, folder, changed, cancel)
}

// New creates a new scratch buffer that can be later written to a file.
func (e *Editor) New() { e.push(NewScratchBuffer()) }

// OpenBuffer adds the provided buffer to the stack.
func (e *Editor) OpenBuffer(b *Buffer) {
	if !e.findAndActivateBuffer(b.Path) {
		e.push(b)
	}
}

// Top returns the currently active Buffer.
func (e *Editor) Top() *Buffer {
	if len(e.bufs) == 0 {
		return nil
	}
	return e.bufs[len(e.bufs)-1]
}

func (e *Editor) findAndActivateBuffer(p string) bool {
	i := slices.IndexFunc(e.bufs, func(b *Buffer) bool { return samePath(b.Path, p) })
	if i >= 0 {
		e.selectBuffer(i)
	}
	return i >= 0
}

func (e *Editor) push(buf *Buffer) {
	defer e.nav.RecordJump(bufferToLocation(e.Top()), bufferToLocation(buf))
	e.cancelCmdLine()
	e.saveTop()
	e.prepareExt(buf)
	e.bufs = append(e.bufs, buf)
}

func (e *Editor) pop() (empty bool) {
	top := e.Top()
	if top == nil {
		return true
	}

	e.cancelCmdLine()
	if e.lastAction.buf == top {
		e.lastAction = bufferAction{}
	}

	_ = top.Close() // TODO: log/handle the error.

	e.bufs = e.bufs[:len(e.bufs)-1]
	e.nav.RecordJump(bufferToLocation(top), bufferToLocation(e.Top()))
	return len(e.bufs) == 0
}

// selectBuffer moves the buffer with index i to the top of the stack.
func (e *Editor) selectBuffer(i int) {
	if i == len(e.bufs)-1 {
		return
	}
	e.cancelCmdLine()
	e.saveTop()
	buf := e.bufs[i]
	e.nav.RecordJump(bufferToLocation(e.Top()), bufferToLocation(buf))
	e.bufs = append(slices.Delete(e.bufs, i, i+1), buf)
}

// buffers iterates over the open buffers from the top of the stack.
func (e *Editor) buffers() iter.Seq[*Buffer] {
	return func(yield func(*Buffer) bool) {
		for _, b := range slices.Backward(e.bufs) {
			if !yield(b) {
				return
			}
		}
	}
}

// samePath checks whether both paths point to the same file, resolving relative paths
// against the working directory.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	return errA == nil && errB == nil && absA == absB
}

// saveTop saves the unsaved changes of the top buffer if it's backed by a file.
func (e *Editor) saveTop() {
	buf := e.Top()
	if buf == nil || !buf.dirty || buf.Path == "" {
		return
	}
	if _, isDir := buf.Content.(*observe.FsContent); isDir {
		return // Its path is only a display name.
	}
	e.execBufferCmd(&Save{buf.Path}) // Formatting may change it.
}
