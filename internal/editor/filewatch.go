package editor

import (
	"slices"
	"time"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/observe"
)

const (
	// fileChangeDelay groups the events of a single file update, so a file that is
	// being written is not read in the middle.
	fileChangeDelay = 50 * time.Millisecond
	// dirChangeDelay groups the changes in a directory tree, like the ones of a git checkout.
	dirChangeDelay = 100 * time.Millisecond
)

// newObserver starts the observer of the files and directories. Tests may replace it to return
// the zero Observer, then nothing is watched.
var newObserver = observe.NewObserver

// fsObserver returns the observer shared by the buffers, starting it on the first use.
func (e *Editor) fsObserver() *observe.Observer {
	if e.observer == nil {
		e.observer = newObserver(func(err error) { e.Logf("watch: %s", err) })
	}
	return e.observer
}

// stopWatching stops watching the files and directories of all the buffers.
func (e *Editor) stopWatching() {
	if e.observer != nil {
		_ = e.observer.Close()
	}
}

// watchFile reloads the buffer content with the updates of its file until the buffer is closed.
func (e *Editor) watchFile(buf *Buffer, updates <-chan observe.Update, cancel func()) {
	buf.unwatch = cancel
	go func() {
		for u := range updates {
			e.Send(CommandFunc(func(e *Editor) { e.handleFileUpdate(buf, u) }))
		}
	}()
}

// handleFileUpdate reloads the buffer with the text of the update. An error keeps the buffer
// as it is: for example, the file is being replaced, or it's removed.
func (e *Editor) handleFileUpdate(buf *Buffer, u observe.Update) {
	if !slices.Contains(e.bufs, buf) {
		return // Closed in the meantime.
	}
	if u.Error != nil {
		e.Logf("watch %s: %s", buf.Path, u.Error)
		return
	}
	if doc, ok := u.Doc.(content.Fingerprint); ok {
		e.reloadBuffer(buf, doc)
	}
}

// watchDir applies the changes of the directories shown in the folder until the buffer is closed.
func (e *Editor) watchDir(buf *Buffer, folder *observe.FsContent, changed <-chan struct{}, cancel func()) {
	buf.unwatch = cancel
	go func() {
		for range changed {
			e.Send(CommandFunc(func(e *Editor) {
				folder.ApplyChanges()
				e.renderRequested = true
			}))
		}
	}()
}

// reloadBuffer replaces the buffer content with the text read from the disk.
// Unsaved changes in the buffer are discarded.
// TODO: Consider merging the outside changes with the unsaved ones. Or presenting a choice what version to keep.
func (e *Editor) reloadBuffer(buf *Buffer, doc content.Fingerprint) {
	if !slices.Contains(e.bufs, buf) {
		return // Closed in the meantime.
	}
	fp := doc.OriginFingerprint()
	if fp == buf.srcFingerprint {
		return // Not changed since the last load or save, for example, saved by this editor.
	}

	e.Logf("reload %s", buf.Path)
	buf.srcFingerprint = fp
	buf.replaceContent(doc)
	e.renderRequested = true
	e.handleAfterEdit(buf)
}
