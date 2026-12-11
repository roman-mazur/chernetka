package observe

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	. "rmazur.io/chernetka/internal/content"
)

const testDirDebounce = 10 * time.Millisecond

func TestDir(t *testing.T) {
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "a"))
	writeFile(t, filepath.Join(root, "a", "x.txt"), "x")
	writeFile(t, filepath.Join(root, "f.txt"), "f")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fc, changed := newObserver(t).Dir(ctx, root, testDirDebounce, nil)
	checkListing(t, fc, "> a", "  f.txt")
	waitForSubs(t, fc, 1)

	t.Run("create in the root", func(t *testing.T) {
		writeFile(t, filepath.Join(root, "g.txt"), "g")
		waitForListing(t, fc, changed, "> a", "  f.txt", "  g.txt")
	})
	t.Run("expand", func(t *testing.T) {
		engage(t, fc, "a")
		checkListing(t, fc, "~ a", "\t  x.txt", "  f.txt", "  g.txt")
		waitForSubs(t, fc, 2)
	})
	t.Run("create in an expanded directory", func(t *testing.T) {
		writeFile(t, filepath.Join(root, "a", "y.txt"), "y")
		waitForListing(t, fc, changed, "~ a", "\t  x.txt", "\t  y.txt", "  f.txt", "  g.txt")
	})
	t.Run("expanded directory stays expanded", func(t *testing.T) {
		if err := os.Remove(filepath.Join(root, "f.txt")); err != nil {
			t.Fatal(err)
		}
		waitForListing(t, fc, changed, "~ a", "\t  x.txt", "\t  y.txt", "  g.txt")
	})
	t.Run("collapse", func(t *testing.T) {
		engage(t, fc, "a")
		checkListing(t, fc, "> a", "  g.txt")
		waitForSubs(t, fc, 1)
	})
	t.Run("remove an expanded directory", func(t *testing.T) {
		engage(t, fc, "a")
		waitForSubs(t, fc, 2)
		if err := os.RemoveAll(filepath.Join(root, "a")); err != nil {
			t.Fatal(err)
		}
		waitForListing(t, fc, changed, "  g.txt")
		waitForSubs(t, fc, 1)
	})
	t.Run("cancel", func(t *testing.T) {
		cancel()
		waitForClosed(t, changed)
		waitForSubs(t, fc, 0)
	})
}

func TestDir_ObserverClosed(t *testing.T) {
	root := t.TempDir()
	o := newObserver(t)
	fc, changed := o.Dir(t.Context(), root, testDirDebounce, nil)
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	waitForClosed(t, changed)
	waitForSubs(t, fc, 0)

	fc, changed = o.Dir(t.Context(), root, testDirDebounce, nil)
	waitForClosed(t, changed)
	if fc.watch != nil {
		t.Error("the content is watched after the observer is closed")
	}
}

func TestDir_ZeroObserver(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), "a")
	var o Observer
	fc, changed := o.Dir(t.Context(), root, testDirDebounce, nil)
	waitForClosed(t, changed)
	checkListing(t, fc, "  a.txt")
	fc.ApplyChanges() // No-op.
}

func TestDir_RelativePath(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	writeFile(t, "a.txt", "a")
	fc, changed := newObserver(t).Dir(t.Context(), ".", testDirDebounce, nil)
	if fc.RootPath() != root {
		t.Errorf("root path %q, want %q", fc.RootPath(), root)
	}
	waitForSubs(t, fc, 1)
	t.Chdir(t.TempDir())
	writeFile(t, filepath.Join(root, "b.txt"), "b")
	waitForListing(t, fc, changed, "  a.txt", "  b.txt")
}

// relist is tested on the listings read directly, without the watcher.
func TestFsContent_Relist(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"a/aa", "b"} {
		mkdir(t, filepath.Join(root, d))
	}
	writeFile(t, filepath.Join(root, "a", "aa", "x.txt"), "x")
	writeFile(t, filepath.Join(root, "c"), "c")

	fc := LoadFolder(root, nil)
	fc.rootSub = &dirSub{dir: "."}
	engage(t, fc, "a")
	engage(t, fc, "aa")
	cancelled := map[string]bool{}
	subscribe := func(name, dir string) *dirSub {
		sub := &dirSub{dir: dir, cancel: func() { cancelled[dir] = true }}
		fc.Lines()[slices.IndexFunc(fc.Lines(), func(l Line) bool { return lineName(l) == name })].(*fsEntryLine).sub = sub
		return sub
	}
	subA, subAA := subscribe("a", "a"), subscribe("aa", "a/aa")
	read := func(dir string) listing {
		entries, err := fs.ReadDir(fc.root, dir)
		sortEntries(entries)
		return listing{entries: entries, err: err}
	}
	checkListing(t, fc, "~ a", "\t~ aa", "\t\t  x.txt", "> b", "  c")
	aaLine := fc.Lines()[1]

	t.Run("expanded directories stay expanded", func(t *testing.T) {
		writeFile(t, filepath.Join(root, "0.txt"), "0")
		fc.relist(fc.rootSub, read("."))
		checkListing(t, fc, "~ a", "\t~ aa", "\t\t  x.txt", "> b", "  0.txt", "  c")
		if fc.Lines()[1] != aaLine {
			t.Error("the line of an expanded directory is replaced")
		}
		checkPositions(t, fc)
	})
	t.Run("kind changed", func(t *testing.T) {
		if err := os.Remove(filepath.Join(root, "c")); err != nil {
			t.Fatal(err)
		}
		mkdir(t, filepath.Join(root, "c"))
		fc.relist(fc.rootSub, read("."))
		checkListing(t, fc, "~ a", "\t~ aa", "\t\t  x.txt", "> b", "> c", "  0.txt")
		checkPositions(t, fc)
	})
	t.Run("expanded directory removed", func(t *testing.T) {
		if err := os.RemoveAll(filepath.Join(root, "a", "aa")); err != nil {
			t.Fatal(err)
		}
		fc.relist(subAA, read("a/aa")) // An error: the listing of a shows the removal.
		checkListing(t, fc, "~ a", "\t~ aa", "\t\t  x.txt", "> b", "> c", "  0.txt")
		fc.relist(subA, read("a"))
		checkListing(t, fc, "~ a", "> b", "> c", "  0.txt")
		if !cancelled["a/aa"] || cancelled["a"] {
			t.Errorf("cancelled %v, want a/aa", cancelled)
		}
		checkPositions(t, fc)
	})
	t.Run("collapsed directory", func(t *testing.T) {
		engage(t, fc, "a")
		if !cancelled["a"] {
			t.Error("the collapsed directory is watched")
		}
		writeFile(t, filepath.Join(root, "a", "new.txt"), "new")
		fc.relist(subA, read("a")) // Taken after it's collapsed.
		checkListing(t, fc, "> a", "> b", "> c", "  0.txt")
	})
	t.Run("root removed", func(t *testing.T) {
		engage(t, fc, "b")
		subscribe("b", "b")
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		fc.relist(fc.rootSub, read("."))
		if fc.Len() != 1 || fc.Lines()[0].(*fsEntryLine).err == nil {
			t.Errorf("listing %q, want an error", listingOf(fc))
		}
		if !cancelled["b"] {
			t.Error("the directory of the removed root is watched")
		}
	})
}

// A directory that cannot be watched makes its parent read its listing again: it might be
// removed, and the watcher of the parent may miss that while the watch starts.
func TestFolderWatch_FailedWatchRereadsParent(t *testing.T) {
	root := t.TempDir()
	fc, _ := newObserver(t).Dir(t.Context(), root, testDirDebounce, nil)
	waitForSubs(t, fc, 1)

	parent := &dirSub{dir: ".", triggers: make(chan struct{}, 1)}
	fc.watch.subscribe("missing", nil, parent)
	select {
	case <-parent.triggers:
	case <-time.After(testTimeout):
		t.Fatal("the parent is not read again")
	}
}

func TestFsContent_ParentSub(t *testing.T) {
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "a", "aa"))
	writeFile(t, filepath.Join(root, "b.txt"), "b")
	fc := LoadFolder(root, nil)
	fc.rootSub = &dirSub{dir: "."}
	engage(t, fc, "a")
	subA := &dirSub{dir: "a"}
	fc.Lines()[0].(*fsEntryLine).sub = subA
	checkListing(t, fc, "~ a", "\t> aa", "  b.txt")
	for line, want := range []*dirSub{fc.rootSub, subA, fc.rootSub} {
		if got := fc.parentSub(fc.Lines()[line].(*fsEntryLine)); got != want {
			t.Errorf("line %d: parent %v, want %v", line, got, want)
		}
	}
}

// A line removed by ApplyChanges is not engaged: its position is taken by another line.
func TestFsContent_EngageRemovedLine(t *testing.T) {
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "a"))
	writeFile(t, filepath.Join(root, "b.txt"), "b")
	var opened testOpenFile
	fc := LoadFolder(root, &opened)
	fc.rootSub = &dirSub{dir: "."}
	removed := fc.Lines()[0]

	if err := os.Remove(filepath.Join(root, "a")); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.ReadDir(fc.root, ".")
	fc.relist(fc.rootSub, listing{entries: entries})
	removed.(LineAction).Engage()
	checkListing(t, fc, "  b.txt")
	if opened.lastPath != "" {
		t.Errorf("opened %q", opened.lastPath)
	}
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func lineName(l Line) string { return strings.TrimSpace(strings.TrimLeft(l.String(), "\t")[1:]) }

func engage(t *testing.T, fc *FsContent, name string) {
	t.Helper()
	for _, l := range fc.Lines() {
		if lineName(l) == name {
			l.(LineAction).Engage()
			return
		}
	}
	t.Fatalf("no line %q in %q", name, listingOf(fc))
}

func listingOf(fc *FsContent) []string {
	var lines []string
	for _, l := range fc.Lines() {
		lines = append(lines, l.String())
	}
	return lines
}

func checkListing(t *testing.T, fc *FsContent, want ...string) {
	t.Helper()
	if got := listingOf(fc); !slices.Equal(got, want) {
		t.Errorf("listing %q, want %q", got, want)
	}
}

func checkPositions(t *testing.T, fc *FsContent) {
	t.Helper()
	for i, l := range fc.Lines() {
		if pos := l.(*fsEntryLine).pos; pos != i {
			t.Errorf("line %d (%q) has position %d", i, l, pos)
		}
	}
}

// waitFor applies the changes until the listing matches.
func waitFor(t *testing.T, fc *FsContent, changed <-chan struct{}, ok func(lines []string) bool) {
	t.Helper()
	timeout := time.After(testTimeout)
	for !ok(listingOf(fc)) {
		select {
		case _, open := <-changed:
			if !open {
				t.Fatalf("the channel is closed, the listing is %q", listingOf(fc))
			}
			fc.ApplyChanges()
		case <-timeout:
			t.Fatalf("the listing is %q", listingOf(fc))
		}
	}
	checkPositions(t, fc)
}

func waitForListing(t *testing.T, fc *FsContent, changed <-chan struct{}, want ...string) {
	t.Helper()
	waitFor(t, fc, changed, func(lines []string) bool { return slices.Equal(lines, want) })
}

func waitForSubs(t *testing.T, fc *FsContent, want int) {
	t.Helper()
	deadline := time.Now().Add(testTimeout)
	for fc.watch.activeSubs() != want {
		if time.Now().After(deadline) {
			t.Fatalf("%d subscriptions are running, want %d", fc.watch.activeSubs(), want)
		}
		time.Sleep(time.Millisecond)
	}
}

func waitForClosed(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	timeout := time.After(testTimeout)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-timeout:
			t.Fatal("the channel is not closed")
		}
	}
}
