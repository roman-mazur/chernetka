package treesitter

/*
#include <tree_sitter/api.h>

// chernetka_capture is a capture with the position of its node.
typedef struct {
	uint32_t index;
	TSPoint start, end;
} chernetka_capture;

// chernetka_next_capture moves to the next capture, and reads it, in a single call from Go.
static bool chernetka_next_capture(TSQueryCursor *cursor, TSQueryMatch *match, chernetka_capture *capture) {
	uint32_t i;
	if (!ts_query_cursor_next_capture(cursor, match, &i)) return false;
	const TSQueryCapture *c = &match->captures[i];
	capture->index = c->index;
	capture->start = ts_node_start_point(c->node);
	capture->end = ts_node_end_point(c->node);
	return true;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"iter"
	"regexp"
	"strings"
	"unsafe"
)

// Query finds the nodes of a tree matching its patterns.
type Query struct {
	c            *C.TSQuery
	captureNames []string
	predicates   [][]predicate // by the pattern
}

// predicate is a condition on the text of each node captured with the index.
type predicate struct {
	capture uint32
	holds   func(text []byte) bool
}

// NewQuery compiles a query. The core leaves evaluating the predicates to the bindings:
// the supported ones are #match? and #eq? comparing a capture to a string, and any other is an error.
func NewQuery(lang *Language, source string) (*Query, error) {
	var offset C.uint32_t
	var kind C.TSQueryError
	src := (*C.char)(unsafe.Pointer(unsafe.StringData(source)))
	c := C.ts_query_new(lang.c, src, C.uint32_t(len(source)), &offset, &kind)
	if c == nil {
		return nil, queryError(source, int(offset), kind)
	}

	q := &Query{c: c}
	q.captureNames = make([]string, C.ts_query_capture_count(c))
	for i := range q.captureNames {
		var n C.uint32_t
		name := C.ts_query_capture_name_for_id(c, C.uint32_t(i), &n)
		q.captureNames[i] = C.GoStringN(name, C.int(n))
	}
	q.predicates = make([][]predicate, C.ts_query_pattern_count(c))
	for i := range q.predicates {
		var err error
		if q.predicates[i], err = q.patternPredicates(C.uint32_t(i)); err != nil {
			line := lineNumber(source, int(C.ts_query_start_byte_for_pattern(c, C.uint32_t(i))))
			C.ts_query_delete(c)
			return nil, fmt.Errorf("pattern at line %d: %w", line, err)
		}
	}
	return q, nil
}

func lineNumber(source string, offset int) int {
	return strings.Count(source[:min(offset, len(source))], "\n") + 1
}

func queryError(source string, offset int, kind C.TSQueryError) error {
	var what string
	switch kind {
	case C.TSQueryErrorSyntax:
		what = "syntax error"
	case C.TSQueryErrorNodeType:
		what = "unknown node type"
	case C.TSQueryErrorField:
		what = "unknown field"
	case C.TSQueryErrorCapture:
		what = "unknown capture"
	case C.TSQueryErrorStructure:
		what = "impossible pattern"
	default:
		return errors.New("grammar version is not supported")
	}
	offset = min(offset, len(source))
	near, _, _ := strings.Cut(source[offset:], "\n")
	return fmt.Errorf("line %d: %s at %q", lineNumber(source, offset), what, near)
}

// patternPredicates reads the predicates of the pattern: each is a list of steps
// for its name and its arguments, ended with a done step.
func (q *Query) patternPredicates(pattern C.uint32_t) ([]predicate, error) {
	var n C.uint32_t
	ptr := C.ts_query_predicates_for_pattern(q.c, pattern, &n)
	var res []predicate
	var steps []C.TSQueryPredicateStep
	for _, step := range unsafe.Slice(ptr, n) {
		if step._type != C.TSQueryPredicateStepTypeDone {
			steps = append(steps, step)
			continue
		}
		p, err := q.newPredicate(steps)
		if err != nil {
			return nil, err
		}
		res = append(res, p)
		steps = steps[:0]
	}
	return res, nil
}

func (q *Query) newPredicate(steps []C.TSQueryPredicateStep) (predicate, error) {
	if len(steps) == 0 || steps[0]._type != C.TSQueryPredicateStepTypeString {
		return predicate{}, errors.New("predicate without a name")
	}
	name := q.str(steps[0])
	if name != "match?" && name != "eq?" {
		return predicate{}, fmt.Errorf("predicate #%s is not supported", name)
	}
	if len(steps) != 3 || steps[1]._type != C.TSQueryPredicateStepTypeCapture ||
		steps[2]._type != C.TSQueryPredicateStepTypeString {
		return predicate{}, fmt.Errorf("predicate #%s must have a capture and a string", name)
	}

	p := predicate{capture: uint32(steps[1].value_id)}
	arg := q.str(steps[2])
	if name == "eq?" {
		p.holds = func(text []byte) bool { return string(text) == arg }
		return p, nil
	}
	re, err := regexp.Compile(arg)
	if err != nil {
		return predicate{}, fmt.Errorf("predicate #%s: %w", name, err)
	}
	p.holds = re.Match
	return p, nil
}

// str returns the string of the step.
func (q *Query) str(step C.TSQueryPredicateStep) string {
	var n C.uint32_t
	s := C.ts_query_string_value_for_id(q.c, step.value_id, &n)
	return C.GoStringN(s, C.int(n))
}

// CaptureNames returns the names of the captures by their index.
func (q *Query) CaptureNames() []string { return q.captureNames }

// Capture is a node captured by a query.
type Capture struct {
	Index      uint32 // in Query.CaptureNames
	Start, End Point
}

// Captures returns the captures of the matches in the tree of the text, in the order of the text.
// The tree must not be edited or closed during the iteration.
func (q *Query) Captures(tree *Tree, text []byte) iter.Seq[Capture] {
	return q.captures(tree, text, nil)
}

// CapturesIn returns the captures of the matches that intersect the range, like Captures.
func (q *Query) CapturesIn(tree *Tree, text []byte, r Range) iter.Seq[Capture] {
	return q.captures(tree, text, &r)
}

func (q *Query) captures(tree *Tree, text []byte, r *Range) iter.Seq[Capture] {
	return func(yield func(Capture) bool) {
		cursor := C.ts_query_cursor_new()
		defer C.ts_query_cursor_delete(cursor)
		if r != nil {
			C.ts_query_cursor_set_point_range(cursor, r.Start.c(), r.End.c())
		}
		C.ts_query_cursor_exec(cursor, q.c, C.ts_tree_root_node(tree.c))

		var match C.TSQueryMatch
		var capture C.chernetka_capture
		for C.chernetka_next_capture(cursor, &match, &capture) {
			if !q.satisfied(&match, text) {
				// Its other captures must not be returned.
				C.ts_query_cursor_remove_match(cursor, match.id)
				continue
			}
			if !yield(Capture{Index: uint32(capture.index), Start: point(capture.start), End: point(capture.end)}) {
				return
			}
		}
	}
}

// satisfied reports whether the predicates hold for all the nodes the match captures.
func (q *Query) satisfied(match *C.TSQueryMatch, text []byte) bool {
	predicates := q.predicates[match.pattern_index]
	if len(predicates) == 0 {
		return true
	}
	captures := unsafe.Slice(match.captures, match.capture_count)
	for _, p := range predicates {
		for i := range captures {
			c := &captures[i]
			if uint32(c.index) != p.capture {
				continue
			}
			if !p.holds(text[C.ts_node_start_byte(c.node):C.ts_node_end_byte(c.node)]) {
				return false
			}
		}
	}
	return true
}
