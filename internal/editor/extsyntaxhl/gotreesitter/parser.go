package treesitter

/*
#include <tree_sitter/api.h>
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// Language is a grammar.
type Language struct{ c *C.TSLanguage }

// NewLanguage wraps the TSLanguage a grammar package returns.
func NewLanguage(ptr unsafe.Pointer) *Language {
	return &Language{c: (*C.TSLanguage)(ptr)}
}

// Parser parses texts of one language.
type Parser struct{ c *C.TSParser }

// NewParser returns a parser of the language. It fails if the core doesn't support
// the version of the grammar.
func NewParser(lang *Language) (*Parser, error) {
	p := &Parser{c: C.ts_parser_new()}
	if !C.ts_parser_set_language(p.c, lang.c) {
		p.Close()
		return nil, fmt.Errorf("grammar ABI version %d is not supported, want %d to %d",
			uint32(C.ts_language_abi_version(lang.c)),
			C.TREE_SITTER_MIN_COMPATIBLE_LANGUAGE_VERSION, C.TREE_SITTER_LANGUAGE_VERSION)
	}
	return p, nil
}

// Parse parses the UTF-8 text. The tree of the previous text, if not nil, is reused for the
// parts that did not change: it must be edited to match the new text, see Tree.Edit.
// The new tree does not refer to the text, or to the old tree.
func (p *Parser) Parse(text []byte, old *Tree) *Tree {
	var oldTree *C.TSTree
	if old != nil {
		oldTree = old.c
	}
	// The core reads the text only during the call.
	ptr := (*C.char)(unsafe.Pointer(unsafe.SliceData(text)))
	tree := C.ts_parser_parse_string(p.c, oldTree, ptr, C.uint32_t(len(text)))
	if tree == nil {
		return nil
	}
	return &Tree{c: tree}
}

// Close frees the parser.
func (p *Parser) Close() { C.ts_parser_delete(p.c) }

// Point is a position in a text. The column is in bytes.
type Point struct{ Row, Column uint32 }

func (p Point) c() C.TSPoint {
	return C.TSPoint{row: C.uint32_t(p.Row), column: C.uint32_t(p.Column)}
}

// Edit is a replacement of a part of a text.
type Edit struct {
	StartByte, OldEndByte, NewEndByte             uint32
	StartPosition, OldEndPosition, NewEndPosition Point
}

// Tree is a parsed text.
type Tree struct{ c *C.TSTree }

// Edit adjusts the positions in the tree for an edit of the text.
func (t *Tree) Edit(e Edit) {
	edit := C.TSInputEdit{
		start_byte:    C.uint32_t(e.StartByte),
		old_end_byte:  C.uint32_t(e.OldEndByte),
		new_end_byte:  C.uint32_t(e.NewEndByte),
		start_point:   e.StartPosition.c(),
		old_end_point: e.OldEndPosition.c(),
		new_end_point: e.NewEndPosition.c(),
	}
	C.ts_tree_edit(t.c, &edit)
}

// HasError reports whether the text has syntax errors.
func (t *Tree) HasError() bool {
	return bool(C.ts_node_has_error(C.ts_tree_root_node(t.c)))
}

// Close frees the tree.
func (t *Tree) Close() { C.ts_tree_delete(t.c) }
