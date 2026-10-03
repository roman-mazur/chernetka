package editor

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor/input"
)

func TestRelMove_Dx(t *testing.T) {
	cases := []struct {
		name   string
		lines  []string // one entry per line in the buffer
		cy     int      // which line the cursor is on
		cx     int      // starting byte offset
		d      int      // direction: +1 right, -1 left
		wantCx int
	}{
		// Moving right — plain characters.
		{name: "right/plain first", lines: s("abc"), cx: 0, d: 1, wantCx: 1},
		{name: "right/plain middle", lines: s("abc"), cx: 1, d: 1, wantCx: 2},
		{name: "right/at end no-op", lines: s("abc"), cx: 3, d: 1, wantCx: 3},

		// Moving right — tab (one byte in byte-index world).
		{name: "right/over leading tab", lines: s("\tabc"), cx: 0, d: 1, wantCx: 1},
		{name: "right/plain after tab", lines: s("\tabc"), cx: 1, d: 1, wantCx: 2},
		{name: "right/over tab in middle", lines: s("a\tb"), cx: 1, d: 1, wantCx: 2},
		{name: "right/two tabs second", lines: s("\t\t"), cx: 1, d: 1, wantCx: 2},

		// Moving left — plain characters.
		{name: "left/plain middle", lines: s("abc"), cx: 1, d: -1, wantCx: 0},
		{name: "left/at start no-op", lines: s("abc"), cx: 0, d: -1, wantCx: 0},

		// Moving left — tab.
		{name: "left/over leading tab", lines: s("\tabc"), cx: 1, d: -1, wantCx: 0},
		{name: "left/plain before tab", lines: s("\tabc"), cx: 2, d: -1, wantCx: 1},
		{name: "left/over mid tab", lines: s("a\tb"), cx: 2, d: -1, wantCx: 1},
		{name: "left/two tabs", lines: s("\t\t"), cx: 2, d: -1, wantCx: 1},

		// Multi-byte runes step by rune width.
		{name: "right/over 3-byte rune", lines: s("a日b"), cx: 1, d: 1, wantCx: 4},
		{name: "left/over 3-byte rune", lines: s("a日b"), cx: 4, d: -1, wantCx: 1},

		// Clusters of several code points are a single step.
		{name: "right/over joined emoji", lines: s("a" + testMermaid + "b"), cx: 1, d: 1, wantCx: 1 + len(testMermaid)},
		{name: "left/over joined emoji", lines: s("a" + testMermaid + "b"), cx: 1 + len(testMermaid), d: -1, wantCx: 1},
		{name: "right/over flag", lines: s("a" + testFlag + "b"), cx: 1, d: 1, wantCx: 1 + len(testFlag)},
		{name: "left/over flag", lines: s("a" + testFlag + "b"), cx: 1 + len(testFlag), d: -1, wantCx: 1},
		{name: "right/over combining mark", lines: s("a" + testAccent), cx: 1, d: 1, wantCx: 1 + len(testAccent)},
		{name: "left/over combining mark", lines: s("a" + testAccent), cx: 1 + len(testAccent), d: -1, wantCx: 1},

		// Empty line.
		{name: "empty/right no-op", lines: s(""), cx: 0, d: 1, wantCx: 0},
		{name: "empty/left no-op", lines: s(""), cx: 0, d: -1, wantCx: 0},

		// Correct line is used when cy > 0.
		{name: "cy>0/right plain", lines: s("tab line: \t!", "abc"), cy: 1, cx: 0, d: 1, wantCx: 1},
		{name: "cy>0/right tab", lines: s("abc", "\tabc"), cy: 1, cx: 0, d: 1, wantCx: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ft := make(content.FullText, len(tc.lines))
			for i, l := range tc.lines {
				ft[i] = content.TextLine(l)
			}
			buf := &Buffer{Content: &ft, _c: content.Position{tc.cx, tc.cy}}
			RelMove{Dx: tc.d}.DoOnBuffer(buf, RenderPrefs{TabSize: 4})
			if buf.c().Col != tc.wantCx {
				t.Errorf("cx = %d, want %d (line %q, cx=%d, d=%d)",
					buf.c().Col, tc.wantCx, tc.lines[tc.cy], tc.cx, tc.d)
			}
		})
	}
}

func TestRelMove_Dy_StopsAtClusterStart(t *testing.T) {
	buf := &Buffer{
		Content: &content.FullText{content.TextLine("abcdef"), content.TextLine(testMermaid + "z")},
		_c:      content.Position{Col: 1}, // The screen column within the wide emoji below.
		w:       80,
		h:       10,
	}
	RelMove{Dy: 1}.DoOnBuffer(buf, RenderPrefs{TabSize: 4})
	if got, want := buf.c(), pos(1, 0); got != want {
		t.Errorf("cursor = %s, want %s", got, want)
	}
}

func TestScreenMove_DoOnBuffer(t *testing.T) {
	tenLines := slices.Repeat(content.FullText{content.TextLine("line")}, 10)
	hundredLines := slices.Repeat(content.FullText{content.TextLine("line")}, 100)

	for _, tc := range []struct {
		dy  int // input
		buf Buffer
		// Expected buffer state.
		cx, cy, offset int
	}{
		{
			dy:     1,
			buf:    Buffer{Content: &tenLines, w: 80, h: 39},
			cx:     0,
			cy:     0,
			offset: 0,
		},
		{
			dy:     1,
			buf:    Buffer{Content: &hundredLines, w: 80, h: 39, _c: content.Position{2, 0}},
			cx:     2,
			cy:     38,
			offset: 38,
		},
		{
			dy:     2,
			buf:    Buffer{Content: &hundredLines, w: 80, h: 39, _c: content.Position{3, 5}},
			cx:     3,
			cy:     82,
			offset: 77,
		},
		{
			dy:     -1,
			buf:    Buffer{Content: &hundredLines, w: 80, h: 39, _c: content.Position{1, 60}, offset: 40},
			cx:     1,
			cy:     22,
			offset: 2,
		},
		{
			dy:     -2,
			buf:    Buffer{Content: &hundredLines, w: 80, h: 39, _c: content.Position{1, 60}, offset: 40},
			cx:     1,
			cy:     0,
			offset: 0,
		},
	} {
		name := fmt.Sprintf("content=%d/w=%d/h=%d/cx=%d/cy=%d/offset=%d",
			tc.buf.Content.Len(), tc.buf.w, tc.buf.h, tc.cx, tc.cx, tc.offset)
		t.Run(name, func(t *testing.T) {
			cmd := ScreenMove{ScreenD: tc.dy}
			cmd.DoOnBuffer(&tc.buf, RenderPrefs{TabSize: 4})
			if tc.buf.c().Col != tc.cx {
				t.Errorf("buf.cx = %d, want %d", tc.buf.c().Col, tc.cx)
			}
			if tc.buf.c().Line != tc.cy {
				t.Errorf("buf.cy = %d, want %d", tc.buf.c().Line, tc.cy)
			}
			if tc.buf.offset != tc.offset {
				t.Errorf("buf.offset = %d, want %d", tc.buf.offset, tc.offset)
			}
		})
	}
}

// s is a shorthand for constructing a string slice in table literals.
func s(lines ...string) []string { return lines }

func TestSave(t *testing.T) {
	ftContent, _, err := content.LoadFullText(strings.NewReader("test content\nline 2"))
	if err != nil {
		t.Fatal(err)
	}

	buf := &Buffer{
		Content: &ftContent,
		dirty:   true,
	}
	dstPath := filepath.Join(t.TempDir(), "editor-save")
	save := &Save{DstPath: dstPath}
	save.DoOnBuffer(buf, RenderPrefs{TabSize: 4})

	if buf.dirty {
		t.Error("buffer remains dirty after save")
	}

	outFile, err := os.Open(dstPath)
	if err != nil {
		t.Fatal("cannot open saved file:", err)
	}
	t.Cleanup(func() { _ = outFile.Close() })
	outContent, _, err := content.LoadFullText(outFile)
	if err != nil {
		t.Fatal("cannot read saved file:", err)
	}
	t.Logf("saved content (len=%d): %s", outContent.Len(), outContent)
	if outContent.Len() != ftContent.Len() {
		t.Errorf("wanted %d, got %d lines", ftContent.Len(), outContent.Len())
	}
}

func TestScroll(t *testing.T) {
	ftContent, _, err := content.LoadFullText(strings.NewReader("test content\nline 2\nline 3\nline 4"))
	if err != nil {
		t.Fatal(err)
	}

	buf := &Buffer{
		Content: &ftContent,
		w:       10,
		h:       1,
	}

	prefs := RenderPrefs{TabSize: 4}

	Scroll(input.ScrollDirectionDown).DoOnBuffer(buf, prefs)
	if buf.offset != 1 {
		t.Errorf("scroll not applied, buf.offset=%d", buf.offset)
	}
	Scroll(input.ScrollDirectionDown).DoOnBuffer(buf, prefs)
	if buf.offset != 2 {
		t.Errorf("second scroll not applied, buf.offset=%d", buf.offset)
	}
	Scroll(input.ScrollDirectionDown).DoOnBuffer(buf, prefs)
	if buf.offset != 2 {
		t.Errorf("third scroll should be skipped, buf.offset=%d", buf.offset)
	}
}

func TestScroll_Horizontal(t *testing.T) {
	buf := &Buffer{
		Content: &content.FullText{
			content.TextLine("0123456789abcdef"),
			content.TextLine("0123"),
		},
		w: 12, h: 2,
		hideLineNumbers: true,
	}
	prefs := RenderPrefs{TabSize: 4}
	c := buf.c()

	for _, step := range []struct {
		dir  input.ScrollDirection
		want int
	}{
		{input.ScrollDirectionLeft, 0},
		{input.ScrollDirectionRight, 2},
		{input.ScrollDirectionRight, 4},
		{input.ScrollDirectionRight, 5}, // the end of the widest line is shown
		{input.ScrollDirectionRight, 5},
		{input.ScrollDirectionLeft, 3},
		{input.ScrollDirectionLeft, 1},
		{input.ScrollDirectionLeft, 0},
	} {
		Scroll(step.dir).DoOnBuffer(buf, prefs)
		if buf.xoff != step.want {
			t.Errorf("scroll %d: xoff = %d, want %d", step.dir, buf.xoff, step.want)
		}
	}
	if buf.c() != c {
		t.Errorf("cursor moved to %s", buf.c())
	}

	// Scrolled further by the cursor: scrolling right does not move back.
	buf.xoff = 10
	Scroll(input.ScrollDirectionRight).DoOnBuffer(buf, prefs)
	if buf.xoff != 10 {
		t.Errorf("xoff = %d, want 10", buf.xoff)
	}
}

func TestSwitchMode(t *testing.T) {
	var buf Buffer

	if buf.canEdit() {
		t.Fatal("can edit buffer without content")
	}

	SwitchMode(ModeInsert).DoOnBuffer(&buf, RenderPrefs{TabSize: 4})
	if buf.mode != ModeReview {
		t.Errorf("switched from review to %s for non-editable content", buf.mode)
	}

	textContent := content.FullText{content.TextLine("a line")}
	buf.Content = &textContent
	if !buf.canEdit() {
		t.Fatal("can NOT edit text content")
	}

	SwitchMode(ModeInsert).DoOnBuffer(&buf, RenderPrefs{TabSize: 4})
	if buf.mode != ModeInsert {
		t.Errorf("insert mode not activated: %s", buf.mode)
	}
}

func TestSave_WritesFileAndClearsDirty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.txt")

	ft := content.FullText{
		content.TextLine("first"),
		content.TextLine("second"),
		content.TextLine(""),
	}
	buf := &Buffer{Path: path, Content: &ft, dirty: true}

	(&Save{path}).DoOnBuffer(buf, RenderPrefs{})

	if buf.dirty {
		t.Errorf("dirty = true, want false after save")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if got, want := string(data), "first\nsecond\n"; got != want {
		t.Errorf("file content = %q, want %q", got, want)
	}
}

// formatterData upper-cases the buffer when formatting it.
type formatterData struct{ buf *Buffer }

func (fd formatterData) Format(RenderPrefs) {
	buf := fd.buf
	lines := buf.Content.Lines()
	for i, l := range lines {
		span := content.Span{Start: content.Position{Line: i}, End: content.Position{Line: i, Col: l.Len()}}
		buf.ReplaceText(span, strings.ToUpper(l.String()))
	}
}

func TestSave_Formats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.txt")
	ft := content.FullText{content.TextLine("first"), content.TextLine("")}
	buf := &Buffer{Path: path, Content: &ft}
	buf.ext.extend("fmt", formatterData{buf})

	(&Save{path}).DoOnBuffer(buf, RenderPrefs{})

	if buf.dirty {
		t.Errorf("dirty = true, want false after save")
	}
	if got, want := buf.Text(), "FIRST\n"; got != want {
		t.Errorf("buffer text = %q, want %q", got, want)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "FIRST\n" {
		t.Errorf("file content = %q (%v), want %q", data, err, "FIRST\n")
	}
}

func TestSave_NoPath(t *testing.T) {
	ft := content.FullText{content.TextLine("x")}
	buf := &Buffer{Content: &ft, dirty: true}

	(&Save{""}).DoOnBuffer(buf, RenderPrefs{}) // must not panic

	if !buf.dirty {
		t.Errorf("dirty cleared despite missing path")
	}
}

func TestClipboardCut(t *testing.T) {
	ft := content.FullText{content.TextLine("hello world")}
	buf := &Buffer{Content: &ft, dirty: false}
	prefs := RenderPrefs{TabSize: 4}

	StartTextSelection.DoOnBuffer(buf, prefs)
	buf.updateCursor(content.Position{Line: buf.c().Line, Col: 5})
	StopTextSelection.DoOnBuffer(buf, prefs)

	ClipboardCut.DoOnBuffer(buf, prefs)

	if got, want := clipboard.Read(), "hello"; got != want {
		t.Errorf("clipboard.Read() = %q, want %q", got, want)
	}
	if got, want := ft.Lines()[0].String(), " world"; got != want {
		t.Errorf("line after cut = %q, want %q", got, want)
	}
	if buf.c() != (content.Position{Col: 0, Line: 0}) {
		t.Errorf("cursor after cut = %+v, want start of removed span", buf.c())
	}
	if buf.selecting || len(buf.sel) != 0 {
		t.Errorf("selection not cleared after cut")
	}
	if !buf.dirty {
		t.Error("buffer not marked dirty after cut")
	}
}

func TestClipboardCut_NoSelectionIsNoop(t *testing.T) {
	ft := content.FullText{content.TextLine("hello")}
	buf := &Buffer{Content: &ft}
	ClipboardCut.DoOnBuffer(buf, RenderPrefs{TabSize: 4})
	if got := ft.Lines()[0].String(); got != "hello" {
		t.Errorf("content changed without a selection: %q", got)
	}
}

func TestClipboardCut_NotMutable(t *testing.T) {
	buf := &Buffer{Content: &content.ErrorContent{}}
	buf.sel = []content.Span{{Start: content.Position{}, End: content.Position{Col: 1}}}

	ClipboardCut.DoOnBuffer(buf, RenderPrefs{TabSize: 4}) // must not panic
}

func TestClipboardPaste(t *testing.T) {
	ft := content.FullText{content.TextLine("ad")}
	buf := &Buffer{Content: &ft, _c: content.Position{Col: 1, Line: 0}}
	prefs := RenderPrefs{TabSize: 4}

	clipboard.Write("b\nc")
	ClipboardPaste.DoOnBuffer(buf, prefs)

	if got, want := []string{ft.Lines()[0].String(), ft.Lines()[1].String()}, []string{"ab", "cd"}; got[0] != want[0] || got[1] != want[1] {
		t.Errorf("lines after paste = %q, want %q", got, want)
	}
	if buf.c() != (content.Position{Col: 1, Line: 1}) {
		t.Errorf("cursor after paste = %+v, want %+v", buf.c(), content.Position{Col: 1, Line: 1})
	}
	if !buf.dirty {
		t.Error("buffer not marked dirty after paste")
	}
}

func TestClipboardPaste_NotMutable(t *testing.T) {
	buf := &Buffer{Content: &content.ErrorContent{}}
	clipboard.Write("x")
	ClipboardPaste.DoOnBuffer(buf, RenderPrefs{TabSize: 4}) // must not panic
}

func TestSave_NotMutable(t *testing.T) {
	buf := &Buffer{
		Path:    "irrelevant",
		Content: &content.ErrorContent{Error: os.ErrNotExist},
		dirty:   true,
	}

	(&Save{""}).DoOnBuffer(buf, RenderPrefs{}) // must not panic

	if !buf.dirty {
		t.Errorf("dirty cleared despite non-mutable content")
	}
}

func TestSelectWord(t *testing.T) {
	const line = "some words"
	ft := content.FullText{content.TextLine(line)}
	buf := &Buffer{Content: &ft, _c: content.Position{Col: 1, Line: 0}}
	prefs := RenderPrefs{TabSize: 4}

	SelectWord.DoOnBuffer(buf, prefs)
	if res := buf.SelectedText(); res != "some" {
		t.Errorf("got %q, want %q", res, "some")
	}
	if buf.c().Col != 4 {
		t.Errorf("cursor didn't move on first word selection: %s", buf.c())
	}

	buf.updateCursor(content.Position{Line: buf.c().Line, Col: 5})
	SelectWord.DoOnBuffer(buf, prefs)
	if res := buf.SelectedText(); res != "words" {
		t.Errorf("got %q, want %q", res, "words")
	}
	if buf.c().Col != len(line) {
		t.Errorf("cursor didn't move on second word selection: %s", buf.c())
	}

	t.Run("combining marks", func(t *testing.T) {
		word := "x" + testAccent + "y"
		ft := content.FullText{content.TextLine("- " + word + " -")}
		buf := &Buffer{Content: &ft, _c: content.Position{Col: 2}}
		SelectWord.DoOnBuffer(buf, prefs)
		if res := buf.SelectedText(); res != word {
			t.Errorf("got %q, want %q", res, word)
		}
	})
}

func TestMoveHome(t *testing.T) {
	for _, tc := range []struct {
		line     string
		col, exp int
	}{
		{line: "abc", col: 2, exp: 0},
		{line: "abc", col: 0, exp: 0},
		{line: "  abc", col: 4, exp: 2},
		{line: "  abc", col: 5, exp: 2},
		{line: "  abc", col: 2, exp: 0},
		{line: "  abc", col: 1, exp: 0},
		{line: "\t\tabc", col: 3, exp: 2},
		{line: "   ", col: 3, exp: 0},
		{line: "", col: 0, exp: 0},
	} {
		t.Run(fmt.Sprintf("%q@%d", tc.line, tc.col), func(t *testing.T) {
			buf := &Buffer{Content: &content.FullText{content.TextLine(tc.line)}}
			buf.updateCursor(content.Position{Line: buf.c().Line, Col: tc.col})
			MoveHome.DoOnBuffer(buf, RenderPrefs{})
			if buf.c().Col != tc.exp {
				t.Errorf("col = %d, want %d", buf.c().Col, tc.exp)
			}
		})
	}

	t.Run("twice", func(t *testing.T) {
		buf := &Buffer{Content: &content.FullText{content.TextLine("  abc")}}
		buf.updateCursor(content.Position{Line: buf.c().Line, Col: 4})
		MoveHome.DoOnBuffer(buf, RenderPrefs{})
		MoveHome.DoOnBuffer(buf, RenderPrefs{})
		if buf.c().Col != 0 {
			t.Errorf("col = %d, want 0", buf.c().Col)
		}
	})

	t.Run("no lines", func(t *testing.T) {
		buf := &Buffer{Content: &content.FullText{}}
		MoveHome.DoOnBuffer(buf, RenderPrefs{}) // Must not panic.
	})
}

func TestRelMove_KeepsScreenColumn(t *testing.T) {
	buf := &Buffer{Content: &content.FullText{
		content.TextLine("\t\tx = 1"),
		content.TextLine("        y = 2"),
		content.TextLine("ab"),
		content.TextLine("\tпривіт z"),
		content.TextLine("  \t\tw"), // The tabs take the columns 2-5 and 6-9.
	}}
	prefs := RenderPrefs{TabSize: 4}
	buf.updateCursor(content.Position{Col: 2}) // "x" at the screen column 8.

	steps := []struct {
		dy   int
		want content.Position
	}{
		{1, content.Position{Line: 1, Col: 8}},  // "y" past the spaces.
		{1, content.Position{Line: 2, Col: 2}},  // The line is too short: its end.
		{1, content.Position{Line: 3, Col: 9}},  // The column is kept: "і" after the multibyte letters.
		{1, content.Position{Line: 4, Col: 3}},  // Within a tab: the tab itself.
		{-4, content.Position{Line: 0, Col: 2}}, // Back to "x".
	}
	for i, s := range steps {
		RelMove{Dy: s.dy}.DoOnBuffer(buf, prefs)
		if buf.c() != s.want {
			t.Fatalf("step %d: cursor at %s, want %s", i, buf.c(), s.want)
		}
	}

	// A horizontal move sets a new column.
	RelMove{Dx: 1}.DoOnBuffer(buf, prefs)
	RelMove{Dy: 2}.DoOnBuffer(buf, prefs)
	if want := (content.Position{Line: 2, Col: 2}); buf.c() != want {
		t.Errorf("cursor at %s, want %s", buf.c(), want)
	}
}
