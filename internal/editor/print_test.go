package editor

import (
	"bytes"
	"image/color"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/editor/styles"
	"rmazur.io/chernetka/internal/vt/escape"
)

func TestColorLinePrinter_PrintKeepsClusters(t *testing.T) {
	line := "a" + testMermaid + "b"
	var out bytes.Buffer
	clp := colorLinePrinter{out: &out, tab: "    ", line: line, to: 100}
	clp.print(5, styles.TextStyle{}) // A style ending inside the emoji.
	clp.print(8, styles.TextStyle{}) // One within it.
	clp.print(len(line), styles.TextStyle{})
	if got := out.String(); got != line {
		t.Errorf("printed %q, want %q", got, line)
	}
	if clp.x != 4 {
		t.Errorf("x = %d, want 4", clp.x)
	}
}

func TestShortenText(t *testing.T) {
	const w = minShortened
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{name: "fits", text: "short", want: "short"},
		{name: "ascii", text: "0123456789abcdef", want: "0123456789a…"},
		{name: "wide emoji fits in columns", text: "🌊🌊🌊🌊🌊🌊", want: "🌊🌊🌊🌊🌊🌊"},
		{name: "wide emoji", text: "🌊🌊🌊🌊🌊🌊a", want: "🌊🌊🌊🌊🌊…"},
		{name: "joined emoji", text: "0123456789" + testMermaid + "ab", want: "0123456789…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shortenText(tc.text, w); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestColorLinePrinter_EmitTabSplit(t *testing.T) {
	bg := styles.TextStyle{BgColor: color.Gray{Y: 50}}
	const bgSet, reset = "\x1b[48;2;50;50;50m", "\x1b[0m"

	for _, tc := range []struct {
		name     string
		text     string
		style    styles.TextStyle
		from, to int
		want     string
	}{
		{name: "plain", text: "\t\tfoo", to: 100, want: "        foo"},
		{name: "styled", text: "\t\tfoo", style: bg, to: 100, want: bgSet + "        foo" + reset},
		{name: "styled without tabs", text: "foo", style: bg, to: 100, want: bgSet + "foo" + reset},
		{name: "styled tabs only", text: "\t\t", style: bg, to: 100, want: bgSet + "        " + reset},
		{name: "clipped left", text: "\t\tfoo", style: bg, from: 6, to: 100, want: bgSet + "  foo" + reset},
		{name: "clipped right", text: "\t\tfoo", style: bg, to: 6, want: bgSet + "      " + reset},
		{name: "scrolled away left", text: "\t\tfoo", style: bg, from: 50, to: 100, want: ""},
		{name: "scrolled away right", text: "\t\tfoo", style: bg, from: 0, to: 0, want: ""},
		{name: "empty", text: "", style: bg, to: 100, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			clp := colorLinePrinter{out: &out, tab: "    ", from: tc.from, to: tc.to}
			clp.emitTabSplit(tc.text, tc.style)
			if diff := cmp.Diff(out.String(), tc.want); diff != "" {
				t.Errorf("diff %s, want %q", diff, tc.want)
			}
		})
	}
}

// lineChanges is a LineChangesProvider with fixed changes.
type lineChanges []LineChange

func (lc lineChanges) LineChanges() []LineChange { return lc }

func TestBuffer_Render_LineChanges(t *testing.T) {
	buf := newDiagnosticsTestBuffer("same\nnew\nchanged\n  spaced\nabove deleted\nbroken\nunknown",
		code.Diagnostic{Line: 5, Severity: code.SeverityError, Message: "syntax error"},
	)
	buf.ext.extend("vcs", lineChanges{
		LineUnchanged,
		LineInserted,
		LineModified,
		LineWhitespace,
		LineUnchanged | LineDeletedBelow,
		LineModified | LineDeletedBelow,
		// The changes are computed for an older content without the last line.
	})
	buf.updateCursor(content.Position{Line: 2})

	var out bytes.Buffer
	buf.Render(&out, &RenderPrefs{TabSize: 4})
	t.Log("\n" + out.String())
	rows := strings.Split(out.String(), "\r\n")

	colors := styles.DefaultColors
	for i, want := range []styles.TextStyle{
		{TextColor: colors.Suggestion},
		{TextColor: colors.LineInserted},
		{TextColor: colors.LineModified, Bold: true}, // the cursor line
		{TextColor: colors.LineWhitespace},
		{TextColor: colors.Suggestion, Underline: true, UnderlineColor: colors.LineDeleted},
		// The problem color wins, the deletion is still shown.
		{TextColor: colors.Error, Underline: true, UnderlineColor: colors.LineDeleted},
		{TextColor: colors.Suggestion},
	} {
		var s strings.Builder
		escape.StyleText(&s, strconv.Itoa(i+1)+" ", want)
		if got := strings.TrimPrefix(rows[i], clearLine); !strings.HasPrefix(got, s.String()) {
			t.Errorf("row %d = %q, want the line number %q", i, got, s.String())
		}
	}
}

func TestContentPrinter_LineNumberStyle_UnchangedCursorLine(t *testing.T) {
	buf := newDiagnosticsTestBuffer("a\nb")
	buf.ext.extend("vcs", lineChanges{LineUnchanged, LineInserted})
	var cr contentPrinter
	cr.prepare(buf, 0, 2, &RenderPrefs{TabSize: 4})
	if got, want := cr.lineNumberStyle(0), (styles.TextStyle{TextColor: styles.DefaultColors.LineSelected}); got != want {
		t.Errorf("cursor line style = %+v, want %+v", got, want)
	}
}
