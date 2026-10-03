package treesitter

/*
#include <tree_sitter/api.h>
#include "alloc.h"

static void chernetka_free(void *ptr) { ts_free(ptr); }
*/
import "C"

import "unsafe"

// Range is a part of a text, from the start point to the end point.
type Range struct{ Start, End Point }

// ChangedRanges returns the parts of the text where the syntax of the tree differs from the
// old one, which was edited to match the new text and passed to Parse to make this tree.
func (t *Tree) ChangedRanges(old *Tree) []Range {
	var n C.uint32_t
	ptr := C.ts_tree_get_changed_ranges(old.c, t.c, &n)
	if ptr == nil {
		return nil
	}
	defer C.chernetka_free(unsafe.Pointer(ptr))
	res := make([]Range, n)
	for i, r := range unsafe.Slice(ptr, n) {
		res[i] = Range{point(r.start_point), point(r.end_point)}
	}
	return res
}

// RootNode returns the node of the whole text.
func (t *Tree) RootNode() Node { return Node{C.ts_tree_root_node(t.c)} }

// Node is a node of a tree. It is valid as long as the tree is not edited or closed.
type Node struct{ c C.TSNode }

// ChildCount returns the number of the children, including the anonymous ones.
func (n Node) ChildCount() int { return int(C.ts_node_child_count(n.c)) }

// Child returns the child by its index, in the order of the text.
func (n Node) Child(i int) Node { return Node{C.ts_node_child(n.c, C.uint32_t(i))} }

// Start returns the position where the node starts.
func (n Node) Start() Point { return point(C.ts_node_start_point(n.c)) }

// End returns the position where the node ends.
func (n Node) End() Point { return point(C.ts_node_end_point(n.c)) }

// IsNull reports whether the node is missing, like the parent of the root node.
func (n Node) IsNull() bool { return bool(C.ts_node_is_null(n.c)) }

// Parent returns the node containing this one, or a null node for the root.
func (n Node) Parent() Node { return Node{C.ts_node_parent(n.c)} }

// ByteRange returns the byte offsets of the node start and end in the text.
func (n Node) ByteRange() (start, end uint) {
	return uint(C.ts_node_start_byte(n.c)), uint(C.ts_node_end_byte(n.c))
}

// NamedDescendantForByteRange returns the smallest named node within this one
// that spans the start to end byte range.
func (n Node) NamedDescendantForByteRange(start, end uint) Node {
	return Node{C.ts_node_named_descendant_for_byte_range(n.c, C.uint32_t(start), C.uint32_t(end))}
}

func point(p C.TSPoint) Point { return Point{uint32(p.row), uint32(p.column)} }
