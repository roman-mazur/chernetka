package observe

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	. "rmazur.io/chernetka/internal/content"
)

type OpenFile interface {
	OpenFile(p string)
}

// LoadFolder constructs a Document that represents the OS file system
// at the specified path.
func LoadFolder(dir string, open OpenFile) *FsContent {
	fc := &FsContent{
		rootPath: dir,
		root:     os.DirFS(dir),
		open:     open,
	}
	fc.insert(-1, ".")
	return fc
}

// LoadFS constructs a Document that represents the provided (virtual) FS.
// The OpenFile implementation is supposed to operate with the paths relevant
// to the provided root FS.
func LoadFS(root fs.FS, open OpenFile) *FsContent {
	fc := &FsContent{
		rootPath: ".",
		root:     root,
		open:     open,
	}
	fc.insert(-1, ".")
	return fc
}

// FsContent implements the content Document for a particular directory path.
//
// The content returned by Observer.Dir watches the directories it shows: the root, and the
// expanded ones. The changes are applied by ApplyChanges.
type FsContent struct {
	rootPath string
	root     fs.FS
	open     OpenFile

	lines []Line

	watch   *folderWatch // nil if not watched
	rootSub *dirSub      // watches the root
}

// RootPath returns the directory the content was loaded from.
func (fc *FsContent) RootPath() string { return fc.rootPath }

// DirAt returns the directory selected with the line, as a slash-separated path relative
// to the root ("." for the root itself). It's the directory shown on the line,
// or the parent of the entry shown there otherwise.
func (fc *FsContent) DirAt(line int) string {
	if line < 0 || line >= len(fc.lines) {
		return "."
	}
	fl := fc.lines[line].(*fsEntryLine)
	if fl.isDir() {
		return path.Join(fl.dir, fl.entry.Name())
	}
	return fl.dir
}

// expandedDirs returns the directories whose entries are listed, as slash-separated paths
// relative to the root. The root (".") is always expanded.
func (fc *FsContent) expandedDirs() []string {
	dirs := []string{"."}
	for _, l := range fc.lines {
		if fl := l.(*fsEntryLine); fl.isDir() && fl.expIdx == 1 {
			dirs = append(dirs, path.Join(fl.dir, fl.entry.Name()))
		}
	}
	return dirs
}

// insert lists the directory after the line at pos. It returns the listed entries, or nil if
// the directory cannot be read: an error is shown then.
func (fc *FsContent) insert(pos int, dirPath string) []fs.DirEntry {
	level := 0
	if pos >= 0 && pos < len(fc.lines) {
		level = fc.lines[pos].(*fsEntryLine).level + 1
	}

	entries, err := fs.ReadDir(fc.root, dirPath)
	if err != nil {
		fc.insertLines(pos+1, []Line{&fsEntryLine{dir: dirPath, err: err, pos: pos + 1, level: level}})
		return nil
	}
	sortEntries(entries)

	lines := make([]Line, len(entries))
	for i, entry := range entries {
		lines[i] = &fsEntryLine{
			dir:   dirPath,
			level: level,
			entry: entry,
			pos:   pos + i + 1,
			fc:    fc,
		}
	}
	fc.insertLines(pos+1, lines)
	return entries
}

// sortEntries puts the directories first, sorting by the name.
func sortEntries(entries []fs.DirEntry) {
	slices.SortFunc(entries, func(a, b fs.DirEntry) int {
		if a.IsDir() && !b.IsDir() {
			return -1
		}
		if b.IsDir() && !a.IsDir() {
			return 1
		}
		return strings.Compare(a.Name(), b.Name())
	})
}

func (fc *FsContent) insertLines(pos int, lines []Line) {
	for i := pos; i < len(fc.lines); i++ {
		fc.lines[i].(*fsEntryLine).pos += len(lines)
	}
	fc.lines = slices.Insert(fc.lines, pos, lines...)
}

func (fc *FsContent) collapse(pos int) {
	if pos < 0 || pos >= len(fc.lines)-1 {
		return
	}
	level := fc.lines[pos].(*fsEntryLine).level
	end := pos + 1
	for ; end < len(fc.lines) && fc.lines[end].(*fsEntryLine).level > level; end++ {
	}
	unwatch(fc.lines[pos+1 : end])
	fc.lines = slices.Delete(fc.lines, pos+1, end)

	removedLen := end - pos - 1
	movedPart := fc.lines[pos+1:]
	for i := range movedPart {
		movedPart[i].(*fsEntryLine).pos -= removedLen
	}
}

func (fc *FsContent) Len() int {
	return len(fc.lines)
}

func (fc *FsContent) Lines() []Line {
	return fc.lines
}

type fsEntryLine struct {
	dir   string
	pos   int
	level int
	err   error // error to display
	entry fs.DirEntry

	fc  *FsContent
	sub *dirSub // watches the expanded directory, nil if it's collapsed or not watched

	// mutable state, depends on the Engage action
	display []byte
	expIdx  int
}

const (
	signExpanded = ">~"
)

func (fl *fsEntryLine) String() string {
	if fl.display == nil {
		prefix := strings.Repeat("\t", fl.level) + "  "
		if fl.err != nil {
			fl.display = []byte(prefix + fl.err.Error())
		} else {
			fl.display = []byte(prefix + fl.entry.Name())
		}
	}
	if fl.isDir() {
		fl.display[fl.level] = signExpanded[fl.expIdx]
	}
	return string(fl.display)
}

func (fl *fsEntryLine) samePath(another *fsEntryLine) bool {
	if fl == nil || another == nil {
		return false
	}
	return fl.dir == another.dir && fl.entry != nil && another.entry != nil && fl.name() == another.name()
}

// name returns the entry name or an empty string for the lines showing errors.
func (fl *fsEntryLine) name() string {
	if fl.entry == nil {
		return ""
	}
	return fl.entry.Name()
}

func (fl *fsEntryLine) isDir() bool { return fl.entry != nil && fl.entry.IsDir() }

func (fl *fsEntryLine) Len() int { return len(fl.display) }

func (fl *fsEntryLine) MimeType() string { return "text/filename" }

func (fl *fsEntryLine) Engage() {
	if fl.err != nil || fl.fc == nil {
		return
	}
	if fl.pos >= len(fl.fc.lines) || fl.fc.lines[fl.pos] != fl {
		return // Removed from the listing by ApplyChanges.
	}

	if !fl.entry.IsDir() {
		if open := fl.fc.open; open != nil {
			open.OpenFile(path.Join(fl.dir, fl.entry.Name()))
		}
		return
	}

	fl.expIdx = 1 - fl.expIdx
	switch fl.expIdx {
	case 0:
		unwatch([]Line{fl})
		fl.fc.collapse(fl.pos)
	case 1:
		dir := path.Join(fl.dir, fl.entry.Name())
		if entries := fl.fc.insert(fl.pos, dir); entries != nil && fl.fc.watch != nil {
			fl.sub = fl.fc.watch.subscribe(dir, keysOf(entries), fl.fc.parentSub(fl))
		}
	}
}

// parentSub returns the subscription of the directory that lists the line.
func (fc *FsContent) parentSub(fl *fsEntryLine) *dirSub {
	for i := fl.pos - 1; i >= 0; i-- {
		if p := fc.lines[i].(*fsEntryLine); p.level < fl.level {
			return p.sub
		}
	}
	return fc.rootSub
}

// unwatch stops watching the directories expanded on the lines.
func unwatch(lines []Line) {
	for _, l := range lines {
		if fl := l.(*fsEntryLine); fl.sub != nil {
			fl.sub.cancel()
			fl.sub = nil
		}
	}
}
