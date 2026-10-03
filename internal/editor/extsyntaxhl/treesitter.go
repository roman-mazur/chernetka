package extsyntaxhl

import (
	"embed"
	"fmt"
	"iter"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/code"
	treesitter "rmazur.io/chernetka/internal/editor/extsyntaxhl/gotreesitter"
)

func init() {
	go goGrammar.prepare()
}

// queries holds the highlight queries of the grammars, written for the capture
// names of defaultCaptureTokens.
//
//go:embed grammars/*/highlights.scm
var queries embed.FS

// newGrammar pairs the tree-sitter grammar the load function returns with its
// highlight query, joined from the queries of the named packages of the
// grammars directory. A grammar extending another one, like C++ extends C,
// takes the query of the extended grammar after its own: when two patterns
// capture the same node, the one listed first wins.
func newGrammar(load func() (unsafe.Pointer, error), query ...string) *tsGrammar {
	return &tsGrammar{load: load, query: query}
}

// treeSitter returns a language highlighted with a grammar of its own, see newGrammar.
func treeSitter(load func() (unsafe.Pointer, error), query ...string) *language {
	return &language{newHighlighter: newTreeSitter(newGrammar(load, query...))}
}

// defaultCaptureTokens maps the capture names used by tree-sitter highlight
// queries to editor token types. A dotted name falls back to its prefix, so
// "function.call" without an entry of its own is treated as "function".
var defaultCaptureTokens = map[string]code.TokenType{
	"keyword":  code.TtKeyword,
	"variable": code.TtIdentifier,
	"type":     code.TtTypeRef,
	"module":   code.TtImportRef,
	"function": code.TtFuncDeclaration,
	// A call site is a reference, not a declaration.
	"function.call":   code.TtCall,
	"function.method": code.TtCall,
	"property":        code.TtField,
	"string":          code.TtStringLiteral,
	"escape":          code.TtEscape,
	"number":          code.TtNumberLiteral,
	"constant":        code.TtConstant,
	"comment":         code.TtComment,
	"annotation":      code.TtAnnotation,
	"directive":       code.TtDirective,
	// Code embedded in a string, like an interpolated expression, is plain
	// text again rather than a part of the string.
	"embedded": code.TtIdentifier,
}

// tsGrammar is a tree-sitter grammar paired with its highlight query. Both are
// immutable and shared by every buffer of the language, so they are built once.
type tsGrammar struct {
	load  func() (unsafe.Pointer, error)
	query []string // the packages holding the parts of the highlight query, see newGrammar

	once     sync.Once
	lang     *treesitter.Language
	compiled *treesitter.Query
	// captureTokens resolves a capture index to its token type, which avoids a
	// map lookup for every capture of every parse.
	captureTokens []code.TokenType
	err           error
}

// prepare compiles the grammar and its query on first use. The error is sticky:
// a query that fails to compile will not compile later either.
func (g *tsGrammar) prepare() error {
	g.once.Do(func() {
		ptr, err := g.load()
		if err != nil {
			g.err = err
			return
		}
		g.lang = treesitter.NewLanguage(ptr)
		var query strings.Builder
		for _, pkg := range g.query {
			text, err := queries.ReadFile("grammars/" + pkg + "/highlights.scm")
			if err != nil {
				g.err = err
				return
			}
			query.Write(text)
			query.WriteByte('\n')
		}
		compiled, err := treesitter.NewQuery(g.lang, query.String())
		if err != nil {
			g.err = fmt.Errorf("highlight query: %w", err)
			return
		}
		g.compiled = compiled

		names := compiled.CaptureNames()
		g.captureTokens = make([]code.TokenType, len(names))
		for i, name := range names {
			g.captureTokens[i] = tokenForCapture(defaultCaptureTokens, name)
		}
	})
	return g.err
}

func (g *tsGrammar) tokenType(captureIndex uint32) code.TokenType {
	if int(captureIndex) >= len(g.captureTokens) {
		return code.TtNothing
	}
	return g.captureTokens[captureIndex]
}

// tokenForCapture resolves a capture name against the mapping, falling back to
// ever less specific names. Names with no mapping at all yield TtNothing and
// their captures are dropped, so a query may capture more than we colorize.
func tokenForCapture(tokens map[string]code.TokenType, name string) code.TokenType {
	for {
		if t, ok := tokens[name]; ok {
			return t
		}
		dot := strings.LastIndexByte(name, '.')
		if dot < 0 {
			return code.TtNothing
		}
		name = name[:dot]
	}
}

// tsHighlighter highlights a document by running the grammar's highlight query
// over a tree-sitter parse. The tree of the previous revision is reused for
// parsing the next one when the edits between them are known.
type tsHighlighter struct {
	grammar *tsGrammar
	parser  *treesitter.Parser
	tree    *treesitter.Tree
	parsed  *source // the revision tree is parsed from

	// changed are the ranges of the tree whose syntax changed with the last reparse,
	// if it reused the tree of the previous revision (see changedLines).
	changed      []treesitter.Range
	changedKnown bool
}

func newTreeSitter(g *tsGrammar) func() highlighter {
	return func() highlighter { return &tsHighlighter{grammar: g} }
}

func (h *tsHighlighter) reparse(src *source, edits []textEdit) error {
	if err := h.grammar.prepare(); err != nil {
		h.closeTree()
		return err
	}
	if h.parser == nil {
		parser, err := treesitter.NewParser(h.grammar.lang)
		if err != nil {
			h.closeTree()
			return err
		}
		h.parser = parser
	}

	// The old tree is reused only if it's edited to match the new text:
	// the parser takes it as the parse of the new text otherwise.
	old := h.tree
	if old != nil && len(edits) > 0 {
		for _, e := range edits {
			old.Edit(inputEdit(e))
		}
	} else {
		h.closeTree()
		old = nil
	}
	tree := h.parser.Parse([]byte(src.text), old)
	h.changed, h.changedKnown = nil, false
	if old != nil && tree != nil {
		h.changed, h.changedKnown = tree.ChangedRanges(old), true
	}
	h.closeTree()
	h.tree = tree
	h.parsed = src
	return nil
}

// changedLines implements incrementalHighlighter.
func (h *tsHighlighter) changedLines() (lines [][2]int, ok bool) {
	if !h.changedKnown {
		return nil, false
	}
	for _, r := range h.changed {
		lines = append(lines, [2]int{int(r.Start.Row), int(r.End.Row)})
	}
	return lines, true
}

// expandLines implements incrementalHighlighter: the highlight query matches within the
// top-level nodes, so a node that changed is highlighted again as a whole. The top-level
// nodes are the children of the first node with several, like the declarations of a Go
// file, or the pairs of the object holding a JSON document.
func (h *tsHighlighter) expandLines(first, last int) (int, int) {
	if h.tree == nil {
		return first, last
	}
	root := h.tree.RootNode()
	for root.ChildCount() == 1 {
		root = root.Child(0)
	}
	n := root.ChildCount()
	// The first child ending on the first line or after it.
	i := sort.Search(n, func(i int) bool { return int(root.Child(i).End().Row) >= first })
	for ; i < n; i++ {
		child := root.Child(i)
		start, end := int(child.Start().Row), int(child.End().Row)
		if start > last {
			break
		}
		first, last = min(first, start), max(last, end)
	}
	return first, last
}

// spansOfLines implements incrementalHighlighter.
func (h *tsHighlighter) spansOfLines(src *source, first, last int) iter.Seq[code.Token] {
	r := treesitter.Range{Start: treesitter.Point{Row: uint32(first)}, End: treesitter.Point{Row: uint32(last + 1)}}
	return h.querySpans(src, &r)
}

func (h *tsHighlighter) spans(src *source) iter.Seq[code.Token] {
	return h.querySpans(src, nil)
}

// querySpans runs the highlight query, over the range if it's not nil.
func (h *tsHighlighter) querySpans(src *source, r *treesitter.Range) iter.Seq[code.Token] {
	return func(yield func(code.Token) bool) {
		if h.tree == nil {
			return
		}
		captures := h.grammar.compiled.Captures(h.tree, []byte(src.text))
		if r != nil {
			captures = h.grammar.compiled.CapturesIn(h.tree, []byte(src.text), *r)
		}
		for capture := range captures {
			token := h.grammar.tokenType(capture.Index)
			if token == code.TtNothing {
				continue
			}
			if !yield(tokenFromCapture(capture, token)) {
				return
			}
		}
	}
}

func (h *tsHighlighter) Close() error {
	h.closeTree()
	if h.parser != nil {
		h.parser.Close()
		h.parser = nil
	}
	return nil
}

func (h *tsHighlighter) closeTree() {
	if h.tree != nil {
		h.tree.Close()
		h.tree = nil
	}
	h.parsed = nil
}

// inputEdit returns the tree-sitter edit of the text edit.
func inputEdit(e textEdit) treesitter.Edit {
	point := func(p content.Position) treesitter.Point {
		return treesitter.Point{Row: uint32(p.Line), Column: uint32(p.Col)}
	}
	return treesitter.Edit{
		StartByte:      uint32(e.StartByte),
		OldEndByte:     uint32(e.OldEndByte),
		NewEndByte:     uint32(e.NewEndByte),
		StartPosition:  point(e.StartPosition),
		OldEndPosition: point(e.OldEndPosition),
		NewEndPosition: point(e.NewEndPosition),
	}
}

// tokenFromCapture returns the token of the captured node. Tree-sitter columns are byte
// offsets, as the editor expects.
func tokenFromCapture(c treesitter.Capture, token code.TokenType) code.Token {
	return code.Token{
		Start:     content.Position{Line: int(c.Start.Row), Col: int(c.Start.Column)},
		End:       content.Position{Line: int(c.End.Row), Col: int(c.End.Column)},
		TokenType: token,
	}
}
