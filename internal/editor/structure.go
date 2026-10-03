package editor

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"rmazur.io/chernetka/internal/content"
)

// textStructure finds the enclosing spans of a document that has no syntax tree.
// It knows nothing about languages: the structure is made of words, bracket and
// quote pairs, lines, paragraphs separated by blank lines, and the whole document.
type textStructure struct {
	lines []string
}

func newTextStructure(doc content.Document) textStructure {
	src := doc.Lines()
	lines := make([]string, len(src))
	for i, l := range src {
		lines[i] = l.String()
	}
	return textStructure{lines: lines}
}

// enclosingSpan returns the smallest structure element strictly containing span,
// which must be normalized (Start before End). The whole document is the
// largest element, ok is false when span already covers it.
func (ts textStructure) enclosingSpan(span content.Span) (res content.Span, ok bool) {
	if len(ts.lines) == 0 {
		return res, false
	}
	consider := func(c content.Span) {
		if !strictlyContains(c, span) {
			return
		}
		if !ok || ts.size(c) < ts.size(res) {
			res, ok = c, true
		}
	}

	if w, found := ts.word(span); found {
		consider(w)
	}
	for _, q := range []byte{'"', '\'', '`'} {
		if open, close, found := ts.quotes(span, q); found {
			consider(content.Span{Start: pos(open.Line, open.Col+1), End: close})
			consider(content.Span{Start: open, End: pos(close.Line, close.Col+1)})
		}
	}
	if open, close, found := ts.brackets(span); found {
		consider(content.Span{Start: pos(open.Line, open.Col+1), End: close})
		consider(content.Span{Start: open, End: pos(close.Line, close.Col+1)})
	}

	first, last := span.Start.Line, span.End.Line
	lastLen := len(ts.lines[last])
	// The line without its indentation goes before the whole line.
	indent := len(ts.lines[first]) - len(strings.TrimLeftFunc(ts.lines[first], unicode.IsSpace))
	consider(content.Span{Start: pos(first, min(indent, len(ts.lines[first]))), End: pos(last, lastLen)})
	consider(content.Span{Start: pos(first, 0), End: pos(last, lastLen)})

	for first > 0 && !isBlank(ts.lines[first-1]) {
		first--
	}
	for last < len(ts.lines)-1 && !isBlank(ts.lines[last+1]) {
		last++
	}
	consider(content.Span{Start: pos(first, 0), End: pos(last, len(ts.lines[last]))})

	end := len(ts.lines) - 1
	consider(content.Span{Start: pos(0, 0), End: pos(end, len(ts.lines[end]))})
	return res, ok
}

// word returns the word around span, which must have no other characters.
// Letters, digits, and underscores make up words.
func (ts textStructure) word(span content.Span) (content.Span, bool) {
	if span.Start.Line != span.End.Line {
		return content.Span{}, false
	}
	line := ts.lines[span.Start.Line]
	start, end := span.Start.Col, span.End.Col
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(line[:start])
		if !isIdentRune(r) {
			break
		}
		start -= size
	}
	for end < len(line) {
		r, size := utf8.DecodeRuneInString(line[end:])
		if !isIdentRune(r) {
			break
		}
		end += size
	}
	if !isWord(line[span.Start.Col:span.End.Col]) {
		return content.Span{}, false
	}
	return content.Span{Start: pos(span.Start.Line, start), End: pos(span.Start.Line, end)}, start < end
}

func isWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !isIdentRune(r) }) < 0
}

// isIdentRune reports whether r is a part of an identifier.
func isIdentRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// quotes returns the positions of the q quotes around span on its line. The quotes
// are paired from the line start, and the ones escaped with a backslash are skipped.
func (ts textStructure) quotes(span content.Span, q byte) (open, close content.Position, ok bool) {
	if span.Start.Line != span.End.Line {
		return open, close, false
	}
	line := ts.lines[span.Start.Line]
	opening := -1
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\':
			i++ // Skip the escaped character.
		case line[i] != q:
		case opening < 0:
			opening = i
		default:
			if opening <= span.Start.Col && span.End.Col <= i+1 {
				return pos(span.Start.Line, opening), pos(span.Start.Line, i), true
			}
			opening = -1
		}
	}
	return open, close, false
}

// brackets returns the positions of the innermost bracket pair around span:
// the opening bracket is before span.Start, and the closing one is not before span.End.
// The brackets of different kinds are counted separately.
func (ts textStructure) brackets(span content.Span) (open, close content.Position, ok bool) {
	var depth [256]int
	p := span.Start
	for {
		// Step back by one byte, the brackets are ASCII.
		if p.Col == 0 {
			if p.Line == 0 {
				return open, close, false
			}
			p = pos(p.Line-1, len(ts.lines[p.Line-1]))
			continue
		}
		p.Col--
		b := ts.lines[p.Line][p.Col]
		switch b {
		case ')', ']', '}':
			depth[bracketPair(b)]++
		case '(', '[', '{':
			if depth[b] > 0 {
				depth[b]--
				continue
			}
			if c, found := ts.closingBracket(p); found && !posLess(c, span.End) {
				return p, c, true
			}
			// An unbalanced bracket, or a pair ending inside span: look further back.
		}
	}
}

// closingBracket returns the position of the bracket closing the one at open.
func (ts textStructure) closingBracket(open content.Position) (content.Position, bool) {
	ob := ts.lines[open.Line][open.Col]
	cb := bracketPair(ob)
	depth := 0
	col := open.Col + 1
	for ln := open.Line; ln < len(ts.lines); ln, col = ln+1, 0 {
		line := ts.lines[ln]
		for ; col < len(line); col++ {
			switch line[col] {
			case ob:
				depth++
			case cb:
				if depth == 0 {
					return pos(ln, col), true
				}
				depth--
			}
		}
	}
	return content.Position{}, false
}

// valid reports whether span refers to the positions within the document.
func (ts textStructure) valid(span content.Span) bool {
	for _, p := range []content.Position{span.Start, span.End} {
		if p.Line < 0 || p.Line >= len(ts.lines) || p.Col < 0 || p.Col > len(ts.lines[p.Line]) {
			return false
		}
	}
	return true
}

// size returns the number of bytes in span, counting a line break as one.
func (ts textStructure) size(span content.Span) int {
	n := span.End.Col - span.Start.Col
	for ln := span.Start.Line; ln < span.End.Line; ln++ {
		n += len(ts.lines[ln]) + 1
	}
	return n
}

func isBlank(line string) bool { return strings.TrimSpace(line) == "" }

func pos(line, col int) content.Position { return content.Position{Line: line, Col: col} }

// posLess reports whether a is before b.
func posLess(a, b content.Position) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col
}

// contains reports whether outer contains inner, both normalized.
func contains(outer, inner content.Span) bool {
	return !posLess(inner.Start, outer.Start) && !posLess(outer.End, inner.End)
}

// strictlyContains reports whether outer contains inner and is larger than it.
func strictlyContains(outer, inner content.Span) bool {
	return contains(outer, inner) && outer != inner
}
