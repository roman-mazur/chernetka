package editor

import (
	"strings"
	"testing"

	"rmazur.io/chernetka/internal/content"
)

// structBuffer makes a buffer of text with the cursor at the position marked with |.
func structBuffer(t *testing.T, text string) *Buffer {
	t.Helper()
	var ft content.FullText
	var c content.Position
	for i, line := range strings.Split(text, "\n") {
		if col := strings.IndexByte(line, '|'); col >= 0 {
			c = pos(i, col)
			line = line[:col] + line[col+1:]
		}
		ft = append(ft, content.TextLine(line))
	}
	return &Buffer{Content: &ft, _c: c}
}

func TestExpandSelection_TextStructure(t *testing.T) {
	for _, tc := range []struct {
		name string
		text string   // | marks the cursor
		want []string // the selected text after each expansion
	}{
		{
			name: "word to document",
			text: "first paragraph\n\nsay(hello [wo|rld_1, \"x y\"])\nnext line\n\nlast",
			want: []string{
				"world_1",
				"world_1, \"x y\"",
				"[world_1, \"x y\"]",
				"hello [world_1, \"x y\"]",
				"(hello [world_1, \"x y\"])",
				"say(hello [world_1, \"x y\"])",
				"say(hello [world_1, \"x y\"])\nnext line",
				"first paragraph\n\nsay(hello [world_1, \"x y\"])\nnext line\n\nlast",
				"first paragraph\n\nsay(hello [world_1, \"x y\"])\nnext line\n\nlast", // No larger element.
			},
		},
		{
			name: "quotes",
			text: `print("a \"b|\" c", 'd')`,
			want: []string{
				"b",
				`a \"b\" c`,
				`"a \"b\" c"`,
				`"a \"b\" c", 'd'`,
				`("a \"b\" c", 'd')`,
				`print("a \"b\" c", 'd')`,
			},
		},
		{
			name: "multi-line brackets and indentation",
			text: "func() {\n\tif x {\n\t\ty|()\n\t}\n}",
			want: []string{
				"y",
				"y()",
				"\t\ty()",
				"\n\t\ty()\n\t",
				"{\n\t\ty()\n\t}",
				"if x {\n\t\ty()\n\t}",
				"\tif x {\n\t\ty()\n\t}",
				"\n\tif x {\n\t\ty()\n\t}\n",
				"{\n\tif x {\n\t\ty()\n\t}\n}",
				"func() {\n\tif x {\n\t\ty()\n\t}\n}",
			},
		},
		{
			name: "cursor between words",
			text: "one | two",
			want: []string{"one  two"},
		},
		{
			name: "unicode word",
			text: "x := привіт|_світ + 1",
			want: []string{"привіт_світ", "x := привіт_світ + 1"},
		},
		{
			name: "unbalanced brackets",
			text: "a) (b|\nc",
			want: []string{"b", "a) (b", "a) (b\nc"},
		},
		{
			name: "cursor at empty line",
			text: "a\n|\nb",
			want: []string{"a\n\nb"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := structBuffer(t, tc.text)
			for i, want := range tc.want {
				ExpandSelection.DoOnBuffer(b, RenderPrefs{})
				if got := b.SelectedText(); got != want {
					t.Fatalf("expansion %d: selected %q, want %q", i+1, got, want)
				}
				if b.c() != b.sel[0].End {
					t.Errorf("expansion %d: cursor at %s, selection %v", i+1, b.c(), b.sel)
				}
			}
		})
	}
}

func TestShrinkSelection(t *testing.T) {
	b := structBuffer(t, "f(a, b|c)")
	expand := func() { ExpandSelection.DoOnBuffer(b, RenderPrefs{}) }
	shrink := func() { ShrinkSelection.DoOnBuffer(b, RenderPrefs{}) }
	check := func(step, want string) {
		t.Helper()
		if got := b.SelectedText(); got != want {
			t.Errorf("%s: selected %q, want %q", step, got, want)
		}
	}

	expand()
	expand()
	expand()
	check("expanded", "(a, bc)")
	shrink()
	check("shrunk once", "a, bc")
	shrink()
	check("shrunk twice", "bc")
	expand()
	check("expanded again", "a, bc")
	shrink()
	shrink()
	if b.HasSelection() || b.c() != pos(0, 6) {
		t.Errorf("shrunk to the start: cursor at %s, selection %v", b.c(), b.sel)
	}
	shrink()
	if b.HasSelection() || b.c() != pos(0, 6) {
		t.Errorf("shrunk past the start: cursor at %s, selection %v", b.c(), b.sel)
	}

	// Moving the cursor starts over.
	expand()
	expand()
	RelMove{Dx: -1}.DoOnBuffer(b, RenderPrefs{})
	shrink()
	check("shrunk after moving", "a, bc")
	b.cancelSelection()
	expand()
	shrink()
	shrink()
	check("shrunk after starting over", "")
	if b.c() != pos(0, 6) {
		t.Errorf("cursor at %s after starting over", b.c())
	}
}

func TestExpandSelection_FromSelection(t *testing.T) {
	b := structBuffer(t, "f(abc, d)")
	// The selection made from right to left is expanded too.
	b.sel = []content.Span{{Start: pos(0, 5), End: pos(0, 2)}}
	b.updateCursor(pos(0, 2))
	ExpandSelection.DoOnBuffer(b, RenderPrefs{})
	if got := b.SelectedText(); got != "abc, d" {
		t.Errorf("selected %q", got)
	}
}

// testStructure implements StructureSelector with fixed results.
type testStructure struct {
	spans map[content.Span]content.Span
}

func (ts testStructure) EnclosingSpan(span content.Span) (content.Span, bool) {
	res, ok := ts.spans[span]
	return res, ok
}

func TestExpandSelection_StructureSelector(t *testing.T) {
	b := structBuffer(t, "a|bc def")
	b.ext.extend("test", testStructure{spans: map[content.Span]content.Span{
		{Start: pos(0, 1), End: pos(0, 1)}: {Start: pos(0, 0), End: pos(0, 5)},
		// Not larger: the text structure is used instead.
		{Start: pos(0, 0), End: pos(0, 5)}: {Start: pos(0, 1), End: pos(0, 5)},
	}})
	ExpandSelection.DoOnBuffer(b, RenderPrefs{})
	if got := b.SelectedText(); got != "abc d" {
		t.Errorf("selected %q from the syntax", got)
	}
	ExpandSelection.DoOnBuffer(b, RenderPrefs{})
	if got := b.SelectedText(); got != "abc def" {
		t.Errorf("selected %q from the text", got)
	}
}

func TestStructureSelectionKeys(t *testing.T) {
	newEditor := func(t *testing.T) *Editor {
		e := &Editor{cmdChannel: make(chan Command, 16)}
		e.rPrefs = newRenderPrefs()
		if err := e.OpenReader("", strings.NewReader("call(one, two)\nnext")); err != nil {
			t.Fatal(err)
		}
		e.Top().updateCursor(pos(0, 6))
		return e
	}
	selected := func(e *Editor) string { return e.Top().SelectedText() }

	t.Run("normal mode", func(t *testing.T) {
		e := newEditor(t)
		e.handleInput([]byte("vv"))
		if got := selected(e); got != "one, two" {
			t.Errorf("expanded to %q", got)
		}
		if c := e.Top().c(); c != pos(0, 13) {
			t.Errorf("cursor at %s", c)
		}
		e.handleInput([]byte("V"))
		if got := selected(e); got != "one" {
			t.Errorf("shrunk to %q", got)
		}
		e.handleInput([]byte("x"))
		if got := e.Top().Content.Lines()[0].String(); got != "call(, two)" {
			t.Errorf("deleted the selection: %q", got)
		}
	})

	t.Run("ctrl+w in insert mode", func(t *testing.T) {
		e := newEditor(t)
		e.handleInput([]byte("i\x17\x17\x17"))
		if got := selected(e); got != "(one, two)" {
			t.Errorf("expanded to %q", got)
		}
		e.handleInput([]byte("z"))
		if got := e.Top().Content.Lines()[0].String(); got != "callz" {
			t.Errorf("typed over the selection: %q", got)
		}
	})

	t.Run("ctrl+w in the command line", func(t *testing.T) {
		e := newEditor(t)
		e.handleInput([]byte(":\x17"))
		if e.Top().HasSelection() {
			t.Errorf("expanded to %q", selected(e))
		}
	})
}
