package editor

import (
	"fmt"
	"image/color"
	"io"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/content/symbol"
	"rmazur.io/chernetka/internal/editor/styles"
	"rmazur.io/chernetka/internal/vt/escape"
)

type contentPrinter struct {
	CodeAssist
	SyntaxHighlighter

	b *Buffer

	lines []content.Line
	i, j  int // lines range

	suggestion code.Suggestion
	diags      map[int]code.Diagnostic // the most severe problem of the lines that have them
	changes    []LineChange            // how the lines differ from the committed version

	lnDigits int      // number of digits for line numbers
	lnBuf    [10]byte // buffer for line numbers
	tab      string   // what to render for \t

	_singleBgSpanBuf [1]colorSpan
}

func (cr *contentPrinter) prepare(b *Buffer, i, j int, prefs *RenderPrefs) {
	cr.b = b
	cr.lines = b.Content.Lines()
	_ = cr.lines[i:j] // boundary check
	cr.i, cr.j = i, j
	cr.tab = strings.Repeat(" ", prefs.TabSize)
	cr.lnDigits = nlDigitsLen(j)

	cr.CodeAssist, _ = FindExtData[CodeAssist](b)
	cr.SyntaxHighlighter, _ = FindExtData[SyntaxHighlighter](b)

	if cr.CodeAssist != nil && b.mode == ModeInsert {
		cr.suggestion = cr.TextSuggestion()
	}
	if dp, ok := FindExtData[DiagnosticsProvider](b); ok {
		cr.diags = worstDiagnostics(dp.Diagnostics(), i, j)
	}
	if lcp, ok := FindExtData[LineChangesProvider](b); ok {
		cr.changes = lcp.LineChanges()
	}
}

// worstDiagnostics returns the most severe of diags for every line in [i, j).
func worstDiagnostics(diags []code.Diagnostic, i, j int) map[int]code.Diagnostic {
	var res map[int]code.Diagnostic
	for _, d := range diags {
		if d.Line < i || d.Line >= j {
			continue
		}
		if prev, ok := res[d.Line]; ok && prev.Severity <= d.Severity {
			continue
		}
		if res == nil {
			res = make(map[int]code.Diagnostic)
		}
		res[d.Line] = d
	}
	return res
}

func severityColor(s code.Severity) color.Color {
	if s == code.SeverityError {
		return styles.DefaultColors.Error
	}
	return styles.DefaultColors.Warning
}

// lineNumber updates the current line buffer and returns the pointer to it as a string
// for immediate use. The returned string must not be retained anywhere.
func (cr *contentPrinter) lineNumber(n int) string {
	if cr.lnDigits > len(cr.lnBuf)-1 {
		return fmt.Sprintf("%"+strconv.Itoa(cr.lnDigits)+"d", n)
	}
	i := 0
	for range cr.lnDigits - nlDigitsLen(n) {
		cr.lnBuf[i] = ' '
		i++
	}
	strconv.AppendInt(cr.lnBuf[i:i], int64(n), 10)
	cr.lnBuf[cr.lnDigits] = ' '
	return unsafe.String(unsafe.SliceData(cr.lnBuf[:]), cr.lnDigits+1)
}

func (cr *contentPrinter) render(out io.Writer) {
	for ln := cr.i; ln < cr.j; ln++ {
		// The rows are separated rather than terminated: an ending on the last row of
		// the screen would scroll it.
		if ln > cr.i {
			printLineEnding(out)
		}
		raw := cr.lines[ln].String()
		escape.ClearLine(out)

		if !cr.b.hideLineNumbers {
			escape.StyleText(out, cr.lineNumber(ln+1), cr.lineNumberStyle(ln))
		}

		lineHL := ln == cr.b.c().Line && !cr.b.noCurrentLineHL
		cr.renderLine(out, ln, raw, lineHL)
		cr.renderLineTail(out, ln, raw, lineHL)

		if !cr.b.hideLineActions && cr.b.lineAction(ln) != nil {
			cr.renderActionMarker(out, lineHL, ln)
		}
	}

}

// lineNumberStyle returns the style of the line number: it shows the cursor line,
// the most severe problem of the line, and how the line is changed since the
// last commit. The problems are more important than the changes, so their color
// wins, but the deletion underline is kept with them. The changed cursor line
// keeps the color of its change and is made bold instead.
func (cr *contentPrinter) lineNumberStyle(ln int) styles.TextStyle {
	style := styles.TextStyle{TextColor: styles.DefaultColors.Suggestion}
	current := ln == cr.b.c().Line
	if current {
		style.TextColor = styles.DefaultColors.LineSelected
	}
	if ln < len(cr.changes) {
		change := cr.changes[ln]
		if c := changeColor(change.Kind()); c != nil {
			style.TextColor = c
			style.Bold = current
		}
		if change.DeletedBelow() {
			style.Underline = true
			style.UnderlineColor = styles.DefaultColors.LineDeleted
		}
	}
	if d, ok := cr.diags[ln]; ok {
		style.TextColor = severityColor(d.Severity)
	}
	return style
}

// changeColor returns the line number color for the kind of change, nil for unchanged lines.
func changeColor(kind LineChange) color.Color {
	switch kind {
	case LineInserted:
		return styles.DefaultColors.LineInserted
	case LineModified:
		return styles.DefaultColors.LineModified
	case LineWhitespace:
		return styles.DefaultColors.LineWhitespace
	default:
		return nil
	}
}

// renderActionMarker shows that the line can be engaged placing a marker in the last column.
// The marker overwrites the line content if it's too long to fit the window.
func (cr *contentPrinter) renderActionMarker(out io.Writer, lineHL bool, ln int) {
	style := styles.TextStyle{TextColor: styles.DefaultColors.LineAction}
	if lineHL {
		style.BgColor = styles.DefaultColors.LineSelectedBg
	}
	screenRow := cr.b.y + ln - cr.i + 1 // lines are rendered starting from the buffer offset
	escape.SetCursorPosition(out, screenRow, cr.b.w)
	escape.StyleText(out, actionMarker, style)
}

const actionMarker = "▶"

func (cr *contentPrinter) renderLine(out io.Writer, ln int, line string, hlLine bool) {
	p := colorLinePrinter{
		out:  out,
		tab:  cr.tab,
		line: line,
		ln:   ln,
		bg:   cr.buildBgSpans(ln, len(line), hlLine),
		from: cr.b.xoff,
		to:   cr.b.xoff + cr.b.textWidth(),
	}

	// The suggestion is shown as ghost text at the cursor, in the middle of
	// the highlighted segments.
	ghostAt := -1
	if cr.hasGhost(ln, line) {
		ghostAt = cr.b.c().Col
	}
	printSegment := func(from, to int, style styles.TextStyle) {
		if from <= ghostAt && ghostAt < to {
			if from < ghostAt {
				p.print(ghostAt, style)
			}
			p.printSuggestion(cr.suggestion.Text, styles.DefaultColors.Suggestion)
			from, ghostAt = ghostAt, -1
		}
		p.print(to, style)
	}

	lastIndex := 0
	if cr.SyntaxHighlighter != nil {
		for _, span := range cr.SyntaxSpans(ln, line) {
			if span.Start > lastIndex {
				printSegment(lastIndex, span.Start, styles.TextStyle{})
			}
			if span.End > len(line) {
				panic(fmt.Errorf("line %d %q, span %s out of range", ln, line, span))
			}
			printSegment(span.Start, span.End, styles.ResolveTokenStyle(span.TokenType))
			lastIndex = span.End
		}
	}
	if lastIndex < len(line) {
		printSegment(lastIndex, len(line), styles.TextStyle{})
	}
	if ghostAt != -1 {
		p.printSuggestion(cr.suggestion.Text, styles.DefaultColors.Suggestion)
	}
}

func (cr *contentPrinter) hasGhost(ln int, line string) bool {
	return ln == cr.b.c().Line && cr.suggestion.Text != "" && cr.b.c().Col <= len(line)
}

// renderLineTail fills the rest of the line after its content: the current
// line background, and the info aligned to the right: about the suggestion, or
// the problem found on the line.
func (cr *contentPrinter) renderLineTail(out io.Writer, ln int, raw string, lineHL bool) {
	used := runeToScreenCol(raw, len(raw), len(cr.tab))
	var (
		info      string
		infoColor = styles.DefaultColors.Suggestion
		shorten   bool // the info may be cut to fit
	)
	if cr.hasGhost(ln, raw) {
		used += symbol.DisplayWidth(cr.suggestion.Text, len(cr.tab))
		info = cr.suggestion.Info
	} else if d, ok := cr.diags[ln]; ok && ln == cr.b.c().Line {
		info, _, _ = strings.Cut(d.Message, "\n")
		infoColor = severityColor(d.Severity)
		shorten = true
	}
	used = max(0, used-cr.b.xoff) // only the visible part takes the space
	free := cr.b.w - used
	if !cr.b.hideLineNumbers {
		free -= cr.lnDigits + 1
	}

	var bg styles.TextStyle
	if lineHL {
		bg.BgColor = styles.DefaultColors.LineSelectedBg
	}
	const gap, margin = 4, 2 // keep the info off the text and the action marker
	if shorten {
		info = shortenText(info, free-gap-margin)
	}
	if infoLen := symbol.DisplayWidth(info, symbol.NoTabExpansion); info != "" && free >= infoLen+gap+margin {
		escape.StyleText(out, strings.Repeat(" ", free-infoLen-margin), bg)
		infoStyle := bg
		infoStyle.TextColor = infoColor
		escape.StyleText(out, info, infoStyle)
		free = margin
	}
	if lineHL && free > 0 {
		escape.StyleText(out, strings.Repeat(" ", free), bg)
	}
}

func (cr *contentPrinter) buildBgSpans(line int, lineLen int, hlLine bool) []colorSpan {
	var spans []colorSpan
	sel := cr.b.selectionsOnLine(line)
	for _, span := range sel {
		spans = append(spans, colorSpan{Span: span, color: styles.DefaultColors.TextSelectedBg})
	}
	// The selection takes priority over the search matches.
	for _, match := range cr.b.searchMatchesOnLine(line, cr.lines[line].String()) {
		overlaps := slices.ContainsFunc(sel, func(s content.Span) bool {
			return s.Start.Col < match.End.Col && match.Start.Col < s.End.Col
		})
		if overlaps {
			continue
		}
		bg := styles.DefaultColors.SearchMatchBg
		if match.Start == cr.b.c() {
			bg = styles.DefaultColors.SearchCursorBg
		}
		spans = append(spans, colorSpan{Span: match, color: bg})
	}

	if len(spans) == 0 {
		if !hlLine {
			return nil
		}
		cs := colorSpan{color: styles.DefaultColors.LineSelectedBg,
			Start: content.Position{Col: 0, Line: line},
			End:   content.Position{Col: lineLen, Line: line}}
		cr._singleBgSpanBuf[0] = cs
		return cr._singleBgSpanBuf[:]
	}
	slices.SortFunc(spans, func(a, b colorSpan) int { return a.Start.Col - b.Start.Col })

	var defBg color.Color
	if hlLine {
		defBg = styles.DefaultColors.LineSelectedBg
	}
	gap := func(from, to int) colorSpan {
		return colorSpan{
			Start: content.Position{Col: from, Line: line},
			End:   content.Position{Col: to, Line: line},
			color: defBg,
		}
	}

	res := make([]colorSpan, 0, 2*len(spans)+1)
	last := 0
	for _, span := range spans {
		if span.Start.Col != last {
			res = append(res, gap(last, span.Start.Col))
		}
		res = append(res, span)
		last = span.End.Col
	}
	if last != lineLen {
		res = append(res, gap(last, lineLen))
	}
	return res
}

type colorSpan struct {
	content.Span
	color color.Color
}

type colorLinePrinter struct {
	out  io.Writer
	tab  string
	line string
	ln   int
	bg   []colorSpan

	li int // what part of the line text has been printed

	x        int // screen column of the printed text
	from, to int // visible screen columns range, the text outside of it is scrolled away
}

func (clp *colorLinePrinter) currentBgIdx() int {
	return slices.IndexFunc(clp.bg, func(cs colorSpan) bool {
		return cs.Start.Col <= clp.li && cs.End.Col >= clp.li
	})
}

// print writes the line up to the to index. A style can't change inside a cluster, as its
// parts would be measured and shown separately: the first style takes all of the cluster.
func (clp *colorLinePrinter) print(to int, style styles.TextStyle) {
	to = symbol.ClusterEnd(clp.line, to)
	if to <= clp.li {
		return
	}
	s := clp.line[clp.li:to]
	appliedStyle := style
	bgIdx := clp.currentBgIdx()
	if bgIdx == -1 {
		appliedStyle.BgColor = nil
		clp.emitTabSplit(s, appliedStyle)
		clp.li = to
		return
	}
	for start := 0; start < len(s); {
		bg := clp.bg[bgIdx]
		// A span ending inside a cluster printed already has nothing left to print.
		end := max(start, min(len(s), symbol.ClusterEnd(clp.line, bg.End.Col)-clp.li))
		appliedStyle.BgColor = bg.color
		clp.emitTabSplit(s[start:end], appliedStyle)
		start = end
		if clp.li+start >= bg.End.Col {
			bgIdx++
		}
	}
	clp.li += len(s)
}

func (clp *colorLinePrinter) printSuggestion(txt string, fg color.Color) {
	style := styles.TextStyle{TextColor: fg}
	if bgIdx := clp.currentBgIdx(); bgIdx != -1 {
		style.BgColor = clp.bg[bgIdx].color
	}

	clp.emitTabSplit(txt, style)
}

// emitTabSplit writes s with the style, expanding tabs.
// The style is set only if some of s is visible.
func (clp *colorLinePrinter) emitTabSplit(s string, style styles.TextStyle) {
	var styleSet bool
	i := 0
	for s := range strings.SplitSeq(s, "\t") {
		if i > 0 {
			if clp.emit(clp.tab, styleSet, style) {
				styleSet = true
			}
		}
		i++
		if clp.emit(s, styleSet, style) {
			styleSet = true
		}
	}
	if styleSet {
		escape.StyleTextReset(clp.out)
	}
}

// emit writes the part of the printed text that falls into the visible columns range.
// It sets the style before the first visible text unless styleSet, and reports whether it did.
func (clp *colorLinePrinter) emit(s string, styleSet bool, style styles.TextStyle) (styleUpdated bool) {
	x := clp.x
	clp.x += symbol.DisplayWidth(s, len(clp.tab))
	if clp.x <= clp.from || x >= clp.to {
		return false
	}
	if x < clp.from || clp.x > clp.to {
		s = symbol.ClipColumns(s, x, clp.from, clp.to)
	}
	if !styleSet {
		styleUpdated = escape.StyleTextSet(clp.out, style)
	}
	_, _ = io.WriteString(clp.out, s)
	return
}

// minShortened is the width text is not shortened below: less isn't readable.
const minShortened = 12

// shortenText cuts s to be no wider than w, marking the cut with an ellipsis.
// s is returned as is if it fits or w is too small to show anything useful.
func shortenText(s string, w int) string {
	if w < minShortened || symbol.DisplayWidth(s, symbol.NoTabExpansion) <= w {
		return s
	}
	end, width := 0, 0
	for cluster, clusterWidth := range symbol.Clusters(s, symbol.NoTabExpansion) {
		if width+clusterWidth > w-1 {
			break
		}
		end += len(cluster)
		width += clusterWidth
	}
	return s[:end] + "…"
}

func nlDigitsLen(x int) int {
	l := 0
	for x > 0 {
		x /= 10
		l++
	}
	return l
}

func printLineEnding(out io.Writer) {
	_, _ = io.WriteString(out, "\r\n")
}
