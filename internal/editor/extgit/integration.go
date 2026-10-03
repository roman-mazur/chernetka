// Package extgit implements an editor extension that shows how the lines of a
// file differ from its version committed to git, coloring the line numbers.
//
// The committed version is read from HEAD with git in the background when a
// file buffer is created. The files that are not committed, like the untracked
// ones or the files outside of a repository, are not marked: every line of them
// would be new, which tells nothing.
//
// The lines are compared again after every edit, in the background: the
// edits made while a comparison runs are compared together once it's done,
// so the editor loop only takes a snapshot of the lines. The comparison of a
// big file is also delayed, so a series of edits is compared once.
//
// The repository is checked for the HEAD changes, like the commits and the
// checkouts made outside the editor, by polling the modification time of a
// few files in its git directory, and the committed version is read again
// when they change. Saving the file needs no reload: it doesn't change HEAD.
package extgit

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"rmazur.io/chernetka/internal/content/change"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/logger"
)

const (
	// defaultPollInterval is how often HEAD is checked for changes by default.
	defaultPollInterval = 2 * time.Second

	// bigFileLines is the number of lines making the comparison of a file slow
	// enough to be delayed by bigFileDelay after an edit.
	bigFileLines = 10000
	bigFileDelay = 100 * time.Millisecond
)

// Integration implements an editor.Extension that compares the buffers of the
// files with their versions committed to git.
type Integration struct {
	logger.LogEmbed
	// PollInterval is how often the repository HEAD is checked for changes.
	// It defaults to 2 seconds.
	PollInterval time.Duration

	initOnce sync.Once
	ctx      context.Context // done when the extension is closed
	cancel   context.CancelFunc
}

func (in *Integration) ID() string { return "git" }

func (in *Integration) init() {
	in.initOnce.Do(func() { in.ctx, in.cancel = context.WithCancel(context.Background()) })
}

func (in *Integration) MakeBufferData(loop editor.Sender, buf *editor.Buffer) editor.BufferExtData {
	if !buf.HoldsTextFile() {
		return nil
	}
	in.init()
	ctx, cancel := context.WithCancel(in.ctx)
	fd := &fileData{in: in, loop: loop, buf: buf, cancel: cancel}
	go fd.watchHead(ctx, buf.Path)
	return fd
}

func (in *Integration) AfterEdit(_ editor.Sender, buf *editor.Buffer, _ []change.Item) {
	if fd, ok := buf.ExtensionData(in.ID()).(*fileData); ok {
		fd.compare()
	}
}

// Close stops reading the repositories.
func (in *Integration) Close() error {
	in.init()
	in.cancel()
	return nil
}

// fileData is the per-buffer extension data. Its fields are only used on the
// editor loop, the background work sends its results there.
type fileData struct {
	in     *Integration
	loop   editor.Sender
	buf    *editor.Buffer
	cancel context.CancelFunc // stops watching HEAD

	head    []string // the lines committed in HEAD, nil if the file is not committed
	changes []editor.LineChange

	comparing bool // a comparison is scheduled or running
	stale     bool // the buffer or HEAD changed since the comparison started
}

// LineChanges returns how the lines differ from the committed version, as of
// the last comparison.
func (fd *fileData) LineChanges() []editor.LineChange { return fd.changes }

// Close stops watching HEAD.
func (fd *fileData) Close() error {
	fd.cancel()
	return nil
}

// watchHead reads the committed version of the file at path, and again every
// time HEAD changes, until ctx is done.
func (fd *fileData) watchHead(ctx context.Context, path string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	gitDir, ok := gitDir(ctx, filepath.Dir(abs))
	if !ok {
		return // Not in a repository, nothing to compare with.
	}
	state := readHeadState(gitDir)
	fd.setHead(headLines(ctx, abs))

	interval := fd.in.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if s := readHeadState(gitDir); s != state {
			state = s
			fd.in.Debugf("HEAD changed, reading %s", path)
			fd.setHead(headLines(ctx, abs))
		}
	}
}

// setHead sends the committed lines to the loop, to compare the buffer with them.
func (fd *fileData) setHead(lines []string, committed bool) {
	fd.loop.Send(editor.CommandFunc(func(e *editor.Editor) {
		fd.head = lines
		if !committed {
			fd.head, fd.changes = nil, nil
			e.RequestRender()
			return
		}
		fd.compare()
	}))
}

// compare starts comparing the buffer with the committed version in the background
// unless it's already being compared: then it's compared again when that's done.
func (fd *fileData) compare() {
	if fd.head == nil {
		return
	}
	if fd.comparing {
		fd.stale = true
		return
	}
	fd.comparing = true
	if fd.buf.Content.Len() < bigFileLines {
		fd.startComparison()
		return
	}
	time.AfterFunc(bigFileDelay, func() {
		fd.loop.Send(editor.CommandFunc(func(*editor.Editor) { fd.startComparison() }))
	})
}

// startComparison takes a snapshot of the buffer lines and compares them in the background.
func (fd *fileData) startComparison() {
	fd.stale = false
	head := fd.head
	if head == nil {
		fd.comparing = false // Not committed anymore after the delay.
		return
	}
	lines := fd.buf.Content.Lines()
	cur := make([]string, len(lines))
	for i, l := range lines {
		cur[i] = l.String()
	}
	go func() {
		changes := lineChanges(head, cur)
		fd.loop.Send(editor.CommandFunc(func(e *editor.Editor) {
			fd.comparing = false
			if fd.head == nil {
				return // Not committed anymore.
			}
			fd.changes = changes
			e.RequestRender()
			if fd.stale {
				fd.compare()
			}
		}))
	}()
}

var (
	_ editor.LineChangesProvider = new(fileData)
)
