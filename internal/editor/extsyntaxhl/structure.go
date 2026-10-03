package extsyntaxhl

import "rmazur.io/chernetka/internal/content"

// EnclosingSpan implements editor.StructureSelector with the nodes of the
// tree-sitter syntax tree. The documents highlighted otherwise have no nodes, and
// the editor falls back to the text structure for them.
func (d *document) EnclosingSpan(span content.Span) (content.Span, bool) {
	// The tree is only parsed after an edit notification: bring it up to date
	// in case the selection is expanded before that.
	d.ensureParsed()
	h, ok := d.hl.(*tsHighlighter)
	if !ok {
		return content.Span{}, false
	}
	return h.enclosingSpan(h.parsed, span)
}

// enclosingSpan returns the span of the smallest named node strictly containing
// span in the tree parsed from src. It returns false if the tree is parsed from
// another revision, or failed to parse.
func (h *tsHighlighter) enclosingSpan(src *source, span content.Span) (content.Span, bool) {
	if h.tree == nil || src == nil || h.parsed != src {
		return content.Span{}, false
	}
	start, okStart := src.offset(span.Start)
	end, okEnd := src.offset(span.End)
	if !okStart || !okEnd || start > end {
		return content.Span{}, false
	}

	for node := h.tree.RootNode().NamedDescendantForByteRange(start, end); !node.IsNull(); node = node.Parent() {
		ns, ne := node.ByteRange()
		ns, ne = trimSpace(src.text, ns, ne)
		// The descendant contains the range, but may be equal to it, and its parents
		// may cover the same range too, like an expression statement does its expression.
		if ns <= start && end <= ne && (ns < start || end < ne) {
			return content.Span{Start: src.position(ns), End: src.position(ne)}, true
		}
	}
	return content.Span{}, false
}

// trimSpace excludes the white space around the text[start:end] range. Some nodes
// include the line breaks terminating them, like a Go statement list does.
func trimSpace(text string, start, end uint) (uint, uint) {
	for start < end && isSpace(text[start]) {
		start++
	}
	for end > start && isSpace(text[end-1]) {
		end--
	}
	return start, end
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

// position returns the position of the byte offset in the text. The offsets
// trimmed by trimSpace have no tree-sitter points, so they are converted here.
func (s *source) position(offset uint) content.Position {
	n := int(offset)
	for i, line := range s.lines {
		if n <= len(line) {
			return content.Position{Line: i, Col: n}
		}
		n -= len(line) + 1
	}
	last := len(s.lines) - 1
	return content.Position{Line: last, Col: len(s.lines[last])}
}

// offset returns the byte offset of p in the text, which joins the lines with "\n".
func (s *source) offset(p content.Position) (uint, bool) {
	if p.Line < 0 || p.Line >= len(s.lines) || p.Col < 0 || p.Col > len(s.lines[p.Line]) {
		return 0, false
	}
	n := p.Col
	for _, line := range s.lines[:p.Line] {
		n += len(line) + 1
	}
	return uint(n), true
}
