// Package observe provides the means to read and watch content on the file system.
package observe

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/watch/dirwatch"
)

// Update is a result of reading or watching a document from the file system.
type Update struct {
	Doc   content.Document
	Error error
}

// Observer reads and watches the content. Its subscriptions share a file system watcher,
// so a directory needed by several of them is watched once.
//
// The zero Observer does not watch: the content is read once, and the update channel is closed.
type Observer struct {
	watcher  *dirwatch.Watcher
	watchErr error       // why watcher could not be started
	onError  func(error) // may be nil

	closeOnce sync.Once
	done      chan struct{} // closed by Close
}

// NewObserver starts an Observer. If the file system watcher cannot be started, the content is
// still read, and the subscriptions get the error. The errors that happen while watching are
// passed to onError, which may be nil.
func NewObserver(onError func(error)) *Observer {
	o := &Observer{done: make(chan struct{}), onError: onError}
	o.watcher, o.watchErr = dirwatch.New(onError)
	return o
}

// Close stops watching and ends all the subscriptions, closing their channels.
func (o *Observer) Close() (err error) {
	o.closeOnce.Do(func() {
		if o.done != nil {
			close(o.done)
		}
		if o.watcher != nil {
			err = o.watcher.Close()
		}
	})
	return err
}

// isClosed reports whether Close was called.
func (o *Observer) isClosed() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}

// File produces a subscripton to the file content update.
// The first document is sent on when the initial read from the file system is completed.
// Provided context is used to cancel the subscripton.
// A relative path is resolved once, when File is called.
func (o *Observer) File(ctx context.Context, p string, debounce time.Duration) <-chan Update {
	ch := make(chan Update, 1)
	if ctx.Err() != nil || o.isClosed() {
		close(ch)
		return ch
	}
	p, err := filepath.Abs(p)
	if err != nil {
		ch <- Update{Error: err}
		close(ch)
		return ch
	}
	go o.observeFile(ctx, ch, p, debounce)
	return ch
}

func (o *Observer) observeFile(ctx context.Context, ch chan Update, p string, debounce time.Duration) {
	defer close(ch)

	if ctx.Err() != nil {
		return
	}
	last := reloadFile(ch, p, readResult{})

	triggers := make(chan struct{}, 1)
	triggers <- struct{}{} // Ensure a read after watch starts to not miss updates.

	watchErr := o.watchErr
	watching := false
	if o.watcher != nil {
		stop, err := startWatch(ctx, o.done, filepath.Dir(p), debounce, func() (func(), error) {
			return o.watchFile(p, debounce, func() { deliver(triggers, struct{}{}) })
		})
		if err != nil {
			watchErr = err
		} else {
			watching = true
			defer stop()
		}
	}

	if watchErr != nil && !o.isClosed() {
		select {
		// Avoid replacing the initial content update.
		case ch <- Update{Error: watchErr}:
		case <-ctx.Done():
			return
		case <-o.done:
			return
		}
	}

	for watching {
		select {
		case <-triggers:
			last = reloadFile(ch, p, last)
		case <-ctx.Done():
			return
		case <-o.done:
			return
		}
	}
}

// watchFile calls changed after the file is written, created, removed, or renamed. The watcher
// reports the writes and the creation of a file, and the changes of a directory listing,
// so the removal is noticed by watching the listing of its directory.
func (o *Observer) watchFile(p string, debounce time.Duration, changed func()) (stop func(), err error) {
	stopFile, err := o.watcher.WatchFile(p, debounce, changed)
	if err != nil {
		return nil, err
	}
	stopDir, err := o.watcher.WatchDir(filepath.Dir(p), debounce, func(paths []string) {
		if slices.Contains(paths, p) {
			changed()
		}
	})
	if err != nil {
		stopFile()
		return nil, err
	}
	return func() { stopFile(); stopDir() }, nil
}

// watchAttempts limits the attempts to start a watch, see startWatch.
const watchAttempts = 5

// startWatch starts a watch of the directory, trying again while it exists. With kqueue (macOS),
// starting a watch lists the directory, and fails if an entry is removed meanwhile.
func startWatch(ctx context.Context, done <-chan struct{}, dir string, delay time.Duration, start func() (stop func(), err error)) (stop func(), err error) {
	for attempt := 1; ; attempt++ {
		if stop, err = start(); err == nil || attempt == watchAttempts {
			return stop, err
		}
		if _, statErr := os.Stat(dir); statErr != nil {
			return nil, err
		}
		select {
		case <-time.After(max(delay, 10*time.Millisecond)):
		case <-ctx.Done():
			return nil, err
		case <-done:
			return nil, err
		}
	}
}

// readResult identifies the result of reading a file: the fingerprint of the text, or the error.
type readResult struct {
	fp  string
	err string
}

// reloadFile reads the file and delivers the text or the error, unless it's the same as the last
// result: an unchanged text, or the same error, like the one of a file that does not exist yet.
func reloadFile(ch chan Update, p string, last readResult) readResult {
	u, res := readFile(p)
	if res != last {
		deliver(ch, u)
	}
	return res
}

func readFile(p string) (Update, readResult) {
	f, err := openRegular(p)
	if err != nil {
		return Update{Error: err}, readResult{err: err.Error()}
	}
	defer f.Close()

	ft, fp, err := content.LoadFullText(f)
	if err != nil {
		return Update{Error: err}, readResult{err: err.Error()}
	}
	return Update{Doc: &file{FullText: &ft, fp: fp}}, readResult{fp: fp}
}

// ErrNotRegular is the error of a path that is not a regular file, like a named pipe or a device.
var ErrNotRegular = errors.New("not a regular file")

// openRegular opens the file, if it's a regular one. Others are not read: opening a named pipe
// waits for a writer, and takes its data from the actual reader, and reading a device may not end.
// The opened file is checked again, as it might have been replaced after the first check.
func openRegular(p string) (*os.File, error) {
	if info, err := os.Stat(p); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: p, Err: ErrNotRegular}
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		if err == nil {
			err = &fs.PathError{Op: "open", Path: p, Err: ErrNotRegular}
		}
		return nil, err
	}
	return f, nil
}

// deliver assumes it works with a buffered channel of 1 and replaces a value already buffered.
// if buffer is empty, a new value is sent.
func deliver[T any](ch chan T, v T) {
	select {
	case <-ch:
	default:
	}
	ch <- v
}

type file struct {
	*content.FullText
	fp string
}

func (f *file) OriginFingerprint() string { return f.fp }
