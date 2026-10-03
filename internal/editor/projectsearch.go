package editor

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"rmazur.io/chernetka/internal/editor/input"
)

// grepPrefix starts the project search in the command line: "grep pattern", also as ":grep pattern".
const grepPrefix = "grep "

// grepFlushInterval limits how often the found matches are sent to the loop to be shown.
const grepFlushInterval = 50 * time.Millisecond

// projectSearch is the state of the project search, see searchProject.
type projectSearch struct {
	pattern string   // the last searched pattern, recalled with ↑ in the prompt
	run     *grepRun // the running search, nil if there's none
}

// grepRun is a project search running in the background. Its results are shown
// in the tool buffer as they are found.
type grepRun struct {
	pattern string
	list    *ToolList
	cancel  context.CancelFunc
	files   int  // the number of files with matches
	done    bool // all the files are searched, or the limit is reached
	limited bool // the search stopped at the limit of matches
}

// title describes the search and its progress for the title row of the tool buffer.
func (r *grepRun) title() string {
	n := len(r.list.Items)
	var info string
	switch {
	case n == 0 && r.done:
		info = "no matches"
	case r.limited:
		info = fmt.Sprintf("first %d matches in %d files", n, r.files)
	default:
		info = fmt.Sprintf("%d matches in %d files", n, r.files)
	}
	if !r.done {
		info += ", searching…"
	}
	return fmt.Sprintf("grep %q  (%s)", r.pattern, info)
}

// searchProject starts searching the project files for the pattern in the background,
// showing the matches in the tool buffer. The search running before is canceled.
// Open buffers with unsaved changes are searched instead of their files.
func (e *Editor) searchProject(pattern string) {
	re, err := compileGrepPattern(pattern)
	if pattern == "" || err != nil {
		return
	}
	e.stopProjectSearch()
	ctx, cancel := context.WithCancel(context.Background())
	run := &grepRun{pattern: pattern, list: new(ToolList), cancel: cancel}
	run.list.Title = run.title()
	e.grep = projectSearch{pattern: pattern, run: run}
	e.showTool(run.list)
	run.list.KeepFocus = true // The updates leave the focus where the user moved it.

	// The buffers are read on the loop only: their text is taken before the search starts.
	s := &grepSearch{re: re, overlay: e.unsavedTexts(), limit: maxGrepMatches}
	root := e.root()
	go run.search(ctx, e, s, root)
}

// stopProjectSearch cancels the running project search, if any.
func (e *Editor) stopProjectSearch() {
	if r := e.grep.run; r != nil {
		r.cancel()
		e.grep.run = nil
	}
}

// search runs on its own goroutine: it lists the project files in the root and sends
// the matches found in them to the loop in batches.
func (r *grepRun) search(ctx context.Context, e *Editor, s *grepSearch, root string) {
	files := grepFiles(root, s.overlay)
	var (
		pending   []ToolItem
		matched   int // files with the pending matches
		lastFlush = time.Now()
	)
	flush := func(done, limited bool) {
		items, n := pending, matched
		pending, matched, lastFlush = nil, 0, time.Now()
		e.Send(CommandFunc(func(e *Editor) { e.addGrepResults(r, items, n, done, limited) }))
	}
	limited := s.run(ctx, files, func(items []ToolItem) {
		if len(items) > 0 {
			pending = append(pending, items...)
			matched++
		}
		if len(pending) > 0 && time.Since(lastFlush) >= grepFlushInterval {
			flush(false, false)
		}
	})
	if ctx.Err() == nil {
		flush(true, limited)
	}
}

// addGrepResults shows the matches found by the search, unless it's not the current one.
// The search is canceled if its list is replaced in the tool buffer by another one.
func (e *Editor) addGrepResults(r *grepRun, items []ToolItem, files int, done, limited bool) {
	if e.grep.run != r {
		return
	}
	if e.tool.list != r.list {
		e.stopProjectSearch()
		return
	}
	r.list.Items = append(r.list.Items, items...)
	r.files += files
	r.done, r.limited = done, limited
	r.list.Title = r.title()
	if done {
		e.stopProjectSearch()
	}
	e.refreshTool(r.list)
}

// grepFiles returns the absolute paths of the files to search in the root: the project files
// (see listProjectFiles) and the open buffers in the root that are not saved yet.
func grepFiles(root string, overlay map[string]string) []string {
	rel := listProjectFiles(root, maxProjectFiles)
	files := make([]string, 0, len(rel))
	listed := make(map[string]bool, len(rel))
	for _, f := range rel {
		p := filepath.Join(root, f)
		files = append(files, p)
		listed[p] = true
	}
	for p := range overlay {
		if !listed[p] && displayPath(root, p) != p {
			files = append(files, p)
		}
	}
	return files
}

// unsavedTexts returns the text of the buffers with unsaved changes by their absolute paths.
func (e *Editor) unsavedTexts() map[string]string {
	texts := make(map[string]string)
	for b := range e.buffers() {
		if !b.HoldsTextFile() || !b.dirty {
			continue
		}
		if p, err := filepath.Abs(b.Path); err == nil {
			texts[p] = b.Text()
		}
	}
	return texts
}

// grepPrompt is shown while the project search pattern is typed after Ctrl+G.
type grepPrompt struct {
	c       *cmdLine
	failure string // why the pattern cannot be compiled
}

// startProjectSearch shows the command line to type the project search pattern.
func (e *Editor) startProjectSearch(buf *Buffer) {
	e.openCmdLine(buf, "", func(c *cmdLine) prompt { return &grepPrompt{c: c} })
}

func (p *grepPrompt) prefix() string { return grepPrefix }

// input recalls the last searched pattern with ↑.
func (p *grepPrompt) input(e *Editor, k input.Key) (handled bool) {
	switch {
	case k == input.Move(input.CursorArrowUp, 0):
		p.c.text = e.grep.pattern
		p.changed(e)
	case k.Special == input.CursorMove:
		// Other cursor keys are ignored.
	default:
		return false
	}
	return true
}

// changed checks the typed pattern.
func (p *grepPrompt) changed(*Editor) {
	p.failure = ""
	if _, err := compileGrepPattern(p.c.text); err != nil {
		p.failure = "invalid pattern"
	}
}

// submit starts the search, an invalid pattern is ignored.
func (p *grepPrompt) submit(e *Editor) (quit bool) {
	if p.failure == "" {
		e.searchProject(p.c.text)
	}
	return false
}

func (p *grepPrompt) cancel(*Editor) {}

func (p *grepPrompt) height(int) int { return 1 }

// render shows why the pattern is invalid, or that the case is ignored.
func (p *grepPrompt) render(out io.Writer, w int) {
	info := p.failure
	if info == "" && p.c.text != "" && !hasUpperLiteral(p.c.text) {
		info = "ignoring case"
	}
	renderCmdline(out, w, p.prefix()+p.c.text, info)
}
