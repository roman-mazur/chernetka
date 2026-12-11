package observe

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	. "rmazur.io/chernetka/internal/content"
	"rmazur.io/watch/dirwatch"
)

// Dir loads the directory listing, and watches the directories it shows: the root, and the ones
// expanded later. After a shown directory changes, the returned channel receives a value, and
// ApplyChanges updates the listing. The channel is closed when the context is cancelled, or
// the Observer is closed.
//
// A relative path is resolved once, when Dir is called. The zero Observer returns the listing
// that is not watched, and a closed channel.
func (o *Observer) Dir(ctx context.Context, p string, debounce time.Duration, open OpenFile) (*FsContent, <-chan struct{}) {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	fc := LoadFolder(p, open)
	changed := make(chan struct{}, 1)
	if o.watcher == nil || ctx.Err() != nil || o.isClosed() {
		close(changed)
		return fc, changed
	}

	ctx, cancel := context.WithCancel(ctx)
	fc.watch = &folderWatch{
		watcher:  o.watcher,
		ctx:      ctx,
		closed:   o.isClosed,
		onError:  o.onError,
		root:     p,
		fsys:     fc.root,
		debounce: debounce,
		changed:  changed,
	}
	var listed []fs.DirEntry
	for _, l := range fc.lines {
		if fl := l.(*fsEntryLine); fl.entry != nil {
			listed = append(listed, fl.entry)
		}
	}
	fc.rootSub = fc.watch.subscribe(".", keysOf(listed), nil)
	go func() {
		select {
		case <-ctx.Done():
		case <-o.done:
		}
		cancel()
		fc.watch.stop()
	}()
	return fc, changed
}

// ApplyChanges updates the listing with the changes of the watched directories. It must be
// called on the goroutine that uses the content, after the channel returned by Observer.Dir
// receives a value. The expanded directories that are still listed stay expanded.
func (fc *FsContent) ApplyChanges() {
	if fc.watch == nil {
		return
	}
	for sub, l := range fc.watch.take() {
		fc.relist(sub, l)
	}
}

// relist replaces the entries of the directory watched by sub.
func (fc *FsContent) relist(sub *dirSub, l listing) {
	start, level := 0, 0 // The first entry of the directory, and the level of its entries.
	if sub != fc.rootSub {
		i := slices.IndexFunc(fc.lines, func(l Line) bool { return l.(*fsEntryLine).sub == sub })
		if i < 0 {
			return // Collapsed, or removed.
		}
		if l.err != nil {
			return // Removed: the listing of its parent shows it.
		}
		start, level = i+1, fc.lines[i].(*fsEntryLine).level+1
	}
	end := start
	for end < len(fc.lines) && fc.lines[end].(*fsEntryLine).level >= level {
		end++
	}

	// The listed entries are kept with the entries of their expanded directories.
	kept := make(map[entryKey][]Line)
	for i := start; i < end; {
		j := i + 1
		for j < end && fc.lines[j].(*fsEntryLine).level > level {
			j++
		}
		fl := fc.lines[i].(*fsEntryLine)
		if fl.entry != nil {
			kept[keyOf(fl.entry)] = fc.lines[i:j]
		}
		i = j
	}

	var lines []Line
	if l.err != nil {
		lines = []Line{&fsEntryLine{dir: sub.dir, err: l.err, level: level}}
	}
	for _, entry := range l.entries {
		k := keyOf(entry)
		if old, ok := kept[k]; ok {
			delete(kept, k)
			lines = append(lines, old...)
			continue
		}
		lines = append(lines, &fsEntryLine{dir: sub.dir, level: level, entry: entry, fc: fc})
	}
	for _, old := range kept {
		unwatch(old)
	}

	fc.lines = slices.Concat(fc.lines[:start], lines, fc.lines[end:])
	for i := start; i < len(fc.lines); i++ {
		fc.lines[i].(*fsEntryLine).pos = i
	}
}

// entryKey identifies a listed entry: an entry replaced by another kind is listed again.
type entryKey struct {
	name string
	dir  bool
}

func keyOf(e fs.DirEntry) entryKey { return entryKey{name: e.Name(), dir: e.IsDir()} }

func keysOf(entries []fs.DirEntry) []entryKey {
	keys := make([]entryKey, len(entries))
	for i, e := range entries {
		keys[i] = keyOf(e)
	}
	slices.SortFunc(keys, func(a, b entryKey) int { return strings.Compare(a.name, b.name) })
	return keys
}

// listing is the result of reading a directory.
type listing struct {
	entries []fs.DirEntry // sorted for the display
	err     error
}

// dirSub watches a shown directory.
type dirSub struct {
	dir      string // slash-separated, relative to the root
	cancel   context.CancelFunc
	triggers chan struct{} // the directory is read when it receives a value
}

// reread reads the directory again.
func (sub *dirSub) reread() {
	select {
	case sub.triggers <- struct{}{}:
	default: // A read is pending already.
	}
}

// folderWatch watches the directories shown by an FsContent. The listings are read on the
// goroutines of the subscriptions, and kept until ApplyChanges takes them.
type folderWatch struct {
	watcher  *dirwatch.Watcher
	ctx      context.Context // cancelled when the content is not watched anymore
	closed   func() bool     // whether the Observer is closed
	onError  func(error)
	root     string // absolute
	fsys     fs.FS
	debounce time.Duration

	mu      sync.Mutex
	pending map[*dirSub]listing
	changed chan struct{} // closed by stop
	stopped bool
	active  int // the running subscriptions, for the tests
}

// subscribe starts watching the shown directory, which has the listed entries. The parent is
// the subscription of the directory that lists it, nil for the root.
func (w *folderWatch) subscribe(dir string, listed []entryKey, parent *dirSub) *dirSub {
	ctx, cancel := context.WithCancel(w.ctx)
	sub := &dirSub{dir: dir, cancel: cancel, triggers: make(chan struct{}, 1)}
	w.mu.Lock()
	w.active++
	w.mu.Unlock()
	go w.run(ctx, sub, listed, parent)
	return sub
}

// run reads the directory every time it changes, until the context is cancelled.
func (w *folderWatch) run(ctx context.Context, sub *dirSub, listed []entryKey, parent *dirSub) {
	defer func() {
		w.mu.Lock()
		w.active--
		w.mu.Unlock()
	}()

	sub.reread() // The directory might be changed before the watch started.
	dir := filepath.Join(w.root, filepath.FromSlash(sub.dir))
	stop, err := startWatch(ctx, nil, dir, w.debounce, func() (func(), error) {
		return w.watcher.WatchDir(dir, w.debounce, func([]string) { sub.reread() })
	})
	if err != nil {
		if parent != nil {
			// It might be removed. The watcher of the parent may miss that, when the removal
			// happens while the watch starts (seen with kqueue on macOS).
			parent.reread()
		}
		if ctx.Err() == nil && !w.closed() && w.onError != nil {
			w.onError(fmt.Errorf("cannot watch %s: %w", sub.dir, err))
		}
		return
	}
	defer stop()

	for {
		select {
		case <-sub.triggers:
			entries, err := fs.ReadDir(w.fsys, sub.dir)
			if keys := keysOf(entries); err == nil && slices.Equal(keys, listed) {
				continue
			} else if err == nil {
				listed = keys
			} else {
				listed = nil // Listed again once it can be read.
			}
			sortEntries(entries)
			w.post(sub, listing{entries: entries, err: err})
		case <-ctx.Done():
			return
		}
	}
}

// post keeps the latest listing of the directory, and notifies the channel of the changes.
func (w *folderWatch) post(sub *dirSub, l listing) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return
	}
	if w.pending == nil {
		w.pending = make(map[*dirSub]listing)
	}
	w.pending[sub] = l
	select {
	case w.changed <- struct{}{}:
	default: // Not received yet.
	}
}

func (w *folderWatch) take() map[*dirSub]listing {
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.pending
	w.pending = nil
	return p
}

// stop closes the channel of the changes.
func (w *folderWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
	close(w.changed)
}

// activeSubs returns the number of the running subscriptions.
func (w *folderWatch) activeSubs() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.active
}
