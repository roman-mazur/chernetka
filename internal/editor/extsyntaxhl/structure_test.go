package extsyntaxhl

import (
	"testing"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor"
)

const structureGoSrc = `package main

func main() {
	if ok {
		fmt.Println("привіт", name)
		return
	}
}
`

// placeCursor moves the cursor to the first non-blank character of the line
// (starting from 1) and then by dx runes.
func placeCursor(buf *editor.Buffer, line, dx int) {
	editor.GoToLine(line).DoOnBuffer(buf, editor.RenderPrefs{})
	editor.RelMove{Dx: dx}.DoOnBuffer(buf, editor.RenderPrefs{})
}

func TestEnclosingSpan_Go(t *testing.T) {
	buf, _ := openDoc(t, "main.go", structureGoSrc)
	// At "name", after a tab and a non-ASCII string.
	placeCursor(buf, 5, len([]rune(`fmt.Println("привіт", na`)))

	steps := []string{
		"name",
		`("привіт", name)`,
		`fmt.Println("привіт", name)`,
		"fmt.Println(\"привіт\", name)\n\t\treturn",
		"{\n\t\tfmt.Println(\"привіт\", name)\n\t\treturn\n\t}",
		"if ok {\n\t\tfmt.Println(\"привіт\", name)\n\t\treturn\n\t}",
		"{\n\tif ok {\n\t\tfmt.Println(\"привіт\", name)\n\t\treturn\n\t}\n}",
		"func main() {\n\tif ok {\n\t\tfmt.Println(\"привіт\", name)\n\t\treturn\n\t}\n}",
		structureGoSrc[:len(structureGoSrc)-1], // The source file without the trailing line break.
		structureGoSrc,                         // The text structure takes over.
	}
	for i, want := range steps {
		editor.ExpandSelection.DoOnBuffer(buf, editor.RenderPrefs{})
		if got := buf.SelectedText(); got != want {
			t.Fatalf("expansion %d: selected %q, want %q", i+1, got, want)
		}
	}
	for i := len(steps) - 2; i >= 0; i-- {
		editor.ShrinkSelection.DoOnBuffer(buf, editor.RenderPrefs{})
		if got := buf.SelectedText(); got != steps[i] {
			t.Fatalf("shrinking to %d: selected %q, want %q", i+1, got, steps[i])
		}
	}
}

func TestEnclosingSpan_Nodes(t *testing.T) {
	buf, ext := openDoc(t, "main.go", structureGoSrc)
	sel := buf.ExtensionData(ext.ID()).(editor.StructureSelector)
	span := func(l1, c1, l2, c2 int) content.Span {
		return content.Span{Start: content.Position{Line: l1, Col: c1}, End: content.Position{Line: l2, Col: c2}}
	}

	for _, tc := range []struct {
		name     string
		in, want content.Span
	}{
		// The columns count bytes: a tab is one, and "привіт" is twelve.
		{name: "cursor in identifier", in: span(4, 31, 4, 31), want: span(4, 30, 4, 34)},
		{name: "cursor on punctuation", in: span(4, 13, 4, 13), want: span(4, 13, 4, 35)},
		{name: "identifier", in: span(4, 30, 4, 34), want: span(4, 13, 4, 35)},
		{name: "part of a node", in: span(4, 3, 4, 8), want: span(4, 2, 4, 13)},
		{name: "keyword", in: span(5, 3, 5, 3), want: span(5, 2, 5, 8)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := sel.EnclosingSpan(tc.in)
			if !ok || got != tc.want {
				t.Errorf("EnclosingSpan(%v) = %v, %t; want %v", tc.in, got, ok, tc.want)
			}
		})
	}

	t.Run("out of range", func(t *testing.T) {
		if got, ok := sel.EnclosingSpan(span(40, 0, 40, 1)); ok {
			t.Errorf("got %v", got)
		}
	})
}

func TestEnclosingSpan_Stale(t *testing.T) {
	buf, ext := openDoc(t, "main.go", structureGoSrc)
	doc := buf.ExtensionData(ext.ID()).(*document)
	h := doc.hl.(*tsHighlighter)
	in := content.Span{Start: content.Position{Line: 2, Col: 1}, End: content.Position{Line: 2, Col: 1}}

	if _, ok := h.enclosingSpan(newSource(structureGoSrc), in); ok {
		t.Error("the tree of another revision is used")
	}

	// An edit the extension is not notified about yet: the tree is parsed again.
	buf.Mutate().Insert(1, content.TextLine("var x = 1"))
	got, ok := doc.EnclosingSpan(content.Span{Start: content.Position{Line: 1, Col: 4}, End: content.Position{Line: 1, Col: 4}})
	if want := (content.Span{Start: content.Position{Line: 1, Col: 4}, End: content.Position{Line: 1, Col: 5}}); !ok || got != want {
		t.Errorf("after the edit: %v, %t; want %v", got, ok, want)
	}
}

func TestEnclosingSpan_Markdown(t *testing.T) {
	buf, ext := openDoc(t, "README.md", "# Title\n\nSome (text here).\n")
	if _, ok := buf.ExtensionData(ext.ID()).(editor.StructureSelector).EnclosingSpan(content.Span{}); ok {
		t.Error("Markdown has no syntax nodes")
	}
	placeCursor(buf, 3, 7)
	editor.ExpandSelection.DoOnBuffer(buf, editor.RenderPrefs{})
	editor.ExpandSelection.DoOnBuffer(buf, editor.RenderPrefs{})
	if got := buf.SelectedText(); got != "text here" {
		t.Errorf("selected %q", got)
	}
}
