package editor

import "rmazur.io/chernetka/internal/content"

// structSelection remembers the selections the structure selection was expanded
// from, so that it can be shrunk back step by step.
type structSelection struct {
	stack   []content.Span // previous selections, normalized; an empty one is just the cursor
	current content.Span   // made by the last expansion or shrink
	version uint64         // of the buffer content when current was made
}

// matches reports whether the selection of b is still the one made by the last
// expansion or shrink. Any other change of the selection, the cursor, or the
// content makes the remembered steps meaningless.
func (ss *structSelection) matches(b *Buffer) bool {
	if b.version != ss.version || b.selecting {
		return false
	}
	if ss.current.Start == ss.current.End {
		return !b.HasSelection() && b.c() == ss.current.Start
	}
	return len(b.sel) == 1 && b.sel[0] == ss.current && b.c() == ss.current.End
}

var (
	// ExpandSelection selects the smallest structure element enclosing the selection,
	// or the one at the cursor if nothing is selected. The elements are the syntax
	// nodes if an extension implements StructureSelector for the buffer, and the
	// words, brackets, quotes, lines, and paragraphs of the text otherwise.
	// The cursor moves to the selection end.
	ExpandSelection = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		if b.Content.Len() == 0 {
			return
		}
		var from content.Span
		if b.structSel.matches(b) {
			from = b.structSel.current
		} else {
			b.structSel.stack = b.structSel.stack[:0]
			from = b.structureStart()
		}
		to, ok := b.enclosingSpan(from)
		if !ok {
			return
		}
		b.structSel.stack = append(b.structSel.stack, from)
		b.selectStructure(to)
	})
	// ShrinkSelection returns to the selection ExpandSelection was run on last time.
	// It does nothing if the selection was changed by something else since then.
	ShrinkSelection = BufferCommandFunc(func(b *Buffer, _ RenderPrefs) {
		n := len(b.structSel.stack)
		if n == 0 || !b.structSel.matches(b) {
			return
		}
		prev := b.structSel.stack[n-1]
		b.structSel.stack = b.structSel.stack[:n-1]
		b.selectStructure(prev)
	})
)

// structureStart returns the span the structure selection is expanded from when
// it is not continued: the last selected span if the cursor is at its end
// (either one), and the empty span at the cursor otherwise.
func (b *Buffer) structureStart() content.Span {
	if n := len(b.sel); n > 0 {
		s := content.Span{Start: b.sel[n-1].Min(), End: b.sel[n-1].Max()}
		if s.Start != s.End && (b.c() == s.Start || b.c() == s.End) {
			return s
		}
	}
	return content.Span{Start: b.c(), End: b.c()}
}

// selectStructure selects span, or just places the cursor if it's empty, and
// remembers it as the current step of the structure selection.
func (b *Buffer) selectStructure(span content.Span) {
	b.selecting = false
	if span.Start == span.End {
		b.sel = nil
		b.updateCursor(span.Start)
	} else {
		b.sel = []content.Span{span}
		b.updateCursor(span.End)
	}
	b.structSel.current = span
	b.structSel.version = b.version
}

// enclosingSpan returns the smallest structure element strictly containing span.
// The syntax tree of an extension is preferred, the text structure is the fallback.
func (b *Buffer) enclosingSpan(span content.Span) (content.Span, bool) {
	ts := newTextStructure(b.Content)
	if s, ok := FindExtData[StructureSelector](b); ok {
		if res, ok := s.EnclosingSpan(span); ok && strictlyContains(res, span) && ts.valid(res) {
			return res, true
		}
	}
	return ts.enclosingSpan(span)
}
