package editor

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/change"
	"rmazur.io/chernetka/internal/content/code"
)

// diagnosticsExt gives the buffers the problems of their files by the base name.
type diagnosticsExt map[string]diagnostics

func (de diagnosticsExt) ID() string { return "diagnostics" }
func (de diagnosticsExt) MakeBufferData(_ Sender, b *Buffer) BufferExtData {
	if d, ok := de[filepath.Base(b.Path)]; ok {
		return d
	}
	return nil
}
func (de diagnosticsExt) AfterEdit(Sender, *Buffer, []change.Item) {}

func TestEditor_ShowProblems(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a.go"), filepath.Join(dir, "b.go"), filepath.Join(dir, "c.go")
	for _, p := range []string{a, b, c} {
		if err := os.WriteFile(p, []byte("l1\nl2 x\nl3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	newEditor := func(ext diagnosticsExt) *Editor {
		e := &Editor{Root: dir, cmdChannel: make(chan Command, 16)}
		e.rPrefs = newRenderPrefs()
		e.Extend(ext)
		t.Cleanup(func() {
			for !e.pop() {
			}
		})
		for _, p := range []string{a, b, c} {
			(&OpenFile{Path: p}).DoOnEditor(e)
		}
		return e
	}

	t.Run("top buffer first", func(t *testing.T) {
		e := newEditor(diagnosticsExt{
			"a.go": {{Line: 0, Severity: code.SeverityWarning, Message: "unused"}},
			"c.go": {
				{Line: 1, Col: 3, Severity: code.SeverityError, Message: "undefined: x\ndetails"},
				{Line: 2, Severity: code.SeverityWarning, Message: "unreachable"},
			},
		})
		e.handleInput([]byte("e"))
		tl := e.tool.list
		if tl == nil || tl.Title != "problems (3)" {
			t.Fatalf("list %+v, want the problems", tl)
		}
		want := []ToolItem{
			{Location: Location{Path: c, Position: content.Position{Line: 1, Col: 3}}, Text: "error: undefined: x"},
			{Location: Location{Path: c, Position: content.Position{Line: 2}}, Text: "warning: unreachable"},
			{Location: Location{Path: a, Position: content.Position{Line: 0}}, Text: "warning: unused"},
		}
		if !reflect.DeepEqual(tl.Items, want) {
			t.Errorf("items %+v, want %+v", tl.Items, want)
		}
		if !e.tool.focused {
			t.Error("the list is not focused")
		}
		e.handleInput([]byte("\r"))
		checkTop(t, e, c, content.Position{Line: 1, Col: 3})
	})

	t.Run("no problems", func(t *testing.T) {
		e := newEditor(diagnosticsExt{"a.go": nil})
		e.handleInput([]byte("e"))
		if e.tool.list == nil || e.tool.list.Title != "no problems" || len(e.tool.list.Items) != 0 {
			t.Fatalf("list %+v, want an empty one", e.tool.list)
		}
		if e.tool.focused {
			t.Error("the empty list takes the focus")
		}
		e.render(bufio.NewWriter(io.Discard))
		e.handleInput([]byte{0x0e}) // Ctrl+N: nowhere to go.
		checkTop(t, e, c, content.Position{})
	})
}

// navigationExt gives every buffer the finders recording what they are asked for.
type navigationExt struct {
	asked []string
}

func (ne *navigationExt) ID() string                                   { return "navigation" }
func (ne *navigationExt) MakeBufferData(Sender, *Buffer) BufferExtData { return navigationFinder{ne} }
func (ne *navigationExt) AfterEdit(Sender, *Buffer, []change.Item)     {}

type navigationFinder struct{ *navigationExt }

func (nf navigationFinder) FindDefinition(_ Sender, pos content.Position) {
	nf.asked = append(nf.asked, "definition "+pos.String())
}
func (nf navigationFinder) FindReferences(_ Sender, pos content.Position) {
	nf.asked = append(nf.asked, "references "+pos.String())
}
func (nf navigationFinder) FindCallers(_ Sender, pos content.Position) {
	nf.asked = append(nf.asked, "callers "+pos.String())
}

func TestEditor_NavigationKeys(t *testing.T) {
	var ext navigationExt
	e := &Editor{cmdChannel: make(chan Command, 16)}
	e.rPrefs = newRenderPrefs()
	e.Extend(&ext)
	if err := e.OpenReader("a.go", strings.NewReader("package a\n\nvar x = foo()\n")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for !e.pop() {
		}
	})
	e.handleInput([]byte("jjlld"))
	e.handleInput([]byte("r"))
	e.handleInput([]byte("c"))
	e.handleInput([]byte("i")) // Not in the insert mode.
	e.handleInput([]byte("drc"))
	pos := content.Position{Line: 2, Col: 2}.String()
	want := []string{"definition " + pos, "references " + pos, "callers " + pos}
	if !reflect.DeepEqual(ext.asked, want) {
		t.Errorf("asked %q, want %q", ext.asked, want)
	}
}
