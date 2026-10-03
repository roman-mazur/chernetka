package editor

import (
	"fmt"
	"io"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/change"
	"rmazur.io/chernetka/internal/content/code"
	"rmazur.io/chernetka/internal/editor/input"
)

// Extension represents an editor extension.
type Extension interface {
	ID() string
	// MakeBufferData creates the extension data of a new buffer. The loop
	// accepts the results of the work the data starts in the background.
	MakeBufferData(loop Sender, buf *Buffer) BufferExtData

	// AfterEdit runs on the editor loop after the buffer is changed. The changes
	// list the edits of the content since MakeBufferData or the previous AfterEdit,
	// in the order they were made: each one is relative to the content left by
	// the previous one. The changes are nil when they are not known, like after
	// the whole content is replaced on a reload: the content is to be taken as new.
	// The extensions are notified in the order they are kept in (see Editor.Extend):
	// the syntax highlighters come first, so the others can use what they found,
	// like the code blocks.
	// The results of the work started in the background are to be sent back to the loop.
	AfterEdit(loop Sender, buf *Buffer, changes []change.Item)
}

// Sender queues the commands to run on the editor loop, where the editor and
// its buffers can be changed. *Editor implements it.
type Sender interface {
	// Send queues the command.
	Send(cmd Command)
	// SendBufferCmd queues the command changing the active buffer, the extensions are
	// notified about the changes.
	SendBufferCmd(cmd BufferCommand)
}

// SyntaxHighlighterExtension can be optionally implemented by an Extension whose buffer data
// implement SyntaxHighlighter. The editor keeps these extensions before the others, so they
// are notified about the edits first (see Extension.AfterEdit).
type SyntaxHighlighterExtension interface {
	Extension
	// HighlightsSyntax only marks the extension.
	HighlightsSyntax()
}

// InsertKeyHandler can be optionally implemented by an Extension to handle the keys
// typed in the insert mode before the editor does.
type InsertKeyHandler interface {
	HandleInsertKey(buf *Buffer, k input.Key) (handled bool)
}

// KeyHandler can be optionally implemented by an Extension to handle the keys
// typed in the buffer, in any mode, before the editor does: the keys the editor
// uses in any mode (like Ctrl+S) and the keys typed in the command line are not
// passed. The results of the work started in the background are to be sent back
// to the loop.
type KeyHandler interface {
	HandleKey(loop Sender, buf *Buffer, k input.Key) (handled bool)
}

// BufferExtData represents data associated with a Buffer and managed by an Extension.
type BufferExtData any

// CodeAssist can be optionally implemented by BufferExtData.
type CodeAssist interface {
	BufferExtData

	TextSuggestion() code.Suggestion
}

// Formatter can be optionally implemented by BufferExtData to format its
// buffer before it's saved.
type Formatter interface {
	BufferExtData

	// Format edits the buffer content into its canonical form, with tabs as
	// wide as prefs tell. It runs on the editor loop, so it must not take
	// long; the buffer may be left as is.
	Format(prefs RenderPrefs)
}

// DefinitionFinder can be optionally implemented by BufferExtData to find where
// the symbol at a position of its buffer is defined.
type DefinitionFinder interface {
	BufferExtData

	// FindDefinition looks for the definition of the symbol at pos in the
	// background. When it's found, a GoTo command is sent to the loop.
	FindDefinition(loop Sender, pos content.Position)
}

// ReferencesFinder can be optionally implemented by BufferExtData to list the
// uses of the symbol at a position of its buffer.
type ReferencesFinder interface {
	BufferExtData

	// FindReferences looks for the uses of the symbol at pos in the
	// background. When they're found, a ToolList is sent to the loop.
	FindReferences(loop Sender, pos content.Position)
}

// CallersFinder can be optionally implemented by BufferExtData to list the
// calls of the function at a position of its buffer.
type CallersFinder interface {
	BufferExtData

	// FindCallers looks for the calls of the function at pos in the
	// background. When they're found, a ToolList is sent to the loop.
	FindCallers(loop Sender, pos content.Position)
}

// DiagnosticsProvider can be optionally implemented by BufferExtData to report
// the problems found in its buffer, like compilation errors. The lines with
// problems are marked, the problems are counted in the status bar, and they
// are listed in the tool buffer with e in normal mode.
type DiagnosticsProvider interface {
	BufferExtData

	// Diagnostics returns the problems sorted by line. They may be found in an
	// older version of the buffer content, so their lines may be out of range.
	Diagnostics() []code.Diagnostic
}

// StructureSelector can be optionally implemented by BufferExtData to expand the
// selection to the syntax nodes of its buffer. The buffers without it, or the
// spans it does not know about, are expanded to the words, brackets, lines, and
// paragraphs of the text.
type StructureSelector interface {
	BufferExtData

	// EnclosingSpan returns the span of the smallest syntax node strictly
	// containing span, which is normalized (Start is not after End), or the
	// smallest node at the cursor if span is empty. It returns false if no node
	// encloses span, or the syntax tree is not up to date with the buffer content.
	EnclosingSpan(span content.Span) (content.Span, bool)
}

// LineChangesProvider can be optionally implemented by BufferExtData to mark
// how the lines of its buffer differ from another version of the file, like
// the one committed to git. The line numbers are colored by the change kinds.
type LineChangesProvider interface {
	BufferExtData

	// LineChanges returns the change of every line, indexed by line. It may be
	// computed for an older version of the buffer content: it may be shorter or
	// longer than the content, the lines past its end are unchanged. The result
	// is read when the buffer is rendered, so it must not be built on every call.
	LineChanges() []LineChange
}

// LineChange tells how a line differs from its other version. It's one of the
// kinds from LineUnchanged to LineWhitespace, possibly combined with the
// LineDeletedBelow flag.
type LineChange uint8

const (
	LineUnchanged  LineChange = iota
	LineInserted              // the line is new
	LineModified              // the line replaces another one
	LineWhitespace            // the line differs from the other version only in white space

	// LineDeletedBelow marks the line right above the place where lines were deleted.
	// The first line has it if the lines before it were deleted.
	LineDeletedBelow LineChange = 1 << 7

	lineChangeKindMask = LineDeletedBelow - 1
)

// Kind returns the change without the LineDeletedBelow flag.
func (lc LineChange) Kind() LineChange { return lc & lineChangeKindMask }

// DeletedBelow reports whether lines were deleted right below the line.
func (lc LineChange) DeletedBelow() bool { return lc&LineDeletedBelow != 0 }

// SyntaxHighlighter can be optionally implemented by BufferExtData.
type SyntaxHighlighter interface {
	BufferExtData

	// SyntaxSpans returns the highlighted regions of the given line.
	// The result is sorted by Start, spans never overlap, and every span stays
	// within the bounds of line. Regions that need no highlight are omitted, so
	// an empty result means the whole line is rendered with the default color.
	SyntaxSpans(lineNumber int, line string) []SyntaxSpan
}

// SyntaxSpan is a half-open [Start, End) byte range of a single line that
// should be rendered with the color of its TokenType.
type SyntaxSpan struct {
	LineNumber int
	Start, End int
	code.TokenType
}

func (ss SyntaxSpan) String() string {
	return fmt.Sprintf("%d:%d:%d:%s", ss.LineNumber, ss.Start, ss.End, ss.TokenType)
}

type bufExtensions struct {
	xData           []extData // data associated with the extensions, in the order they were registered
	actionProviders []content.LineActions
}

type extData struct {
	id   string
	data BufferExtData
}

func (be *bufExtensions) data(id string) BufferExtData {
	for _, x := range be.xData {
		if x.id == id {
			return x.data
		}
	}
	return nil
}

func (be *bufExtensions) extend(id string, data BufferExtData) {
	if data == nil {
		return
	}
	be.xData = append(be.xData, extData{id: id, data: data})
	if p, ok := data.(content.LineActions); ok {
		be.actionProviders = append(be.actionProviders, p)
	}
}

func (be *bufExtensions) close(allErrors *[]error) {
	for _, x := range be.xData {
		if closer, ok := x.data.(io.Closer); ok {
			*allErrors = append(*allErrors, closer.Close())
		}
	}
}

// FindExtData returns the data associated with the buffer by the first registered extension
// that implements T. It lets extensions use each other's data without knowing their IDs.
func FindExtData[T any](b *Buffer) (res T, ok bool) {
	for _, x := range b.ext.xData {
		if res, ok = x.data.(T); ok {
			return res, true
		}
	}
	return res, false
}
