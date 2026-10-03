package extgit

import (
	"strings"
	"unicode"

	"rmazur.io/chernetka/internal/editor"
)

// maxEditDistance limits the work of the diff: the memory it takes grows with
// the square of the number of the changed lines. The lines between the first
// and the last change of more different texts are all treated as modified.
const maxEditDistance = 1000

// lineChanges compares the current lines with their base version and returns
// the change of every current line.
//
// The lines are matched ignoring the white space, with the Myers diff: a matched
// line that differs in white space only is a LineWhitespace change. Every run of
// unmatched lines is a hunk where the current lines replace the base ones: the
// first of them are modified, one per a replaced base line, and the rest are
// inserted. When the hunk has more base lines than current ones, the line right
// above the place where the extra lines were is marked with LineDeletedBelow:
// the last current line of the hunk, or the line before a pure deletion.
func lineChanges(base, cur []string) []editor.LineChange {
	res := make([]editor.LineChange, len(cur))
	if len(cur) == 0 {
		return res
	}
	a, b := lineIDs(base, cur)

	// Most edits are local: the common prefix and suffix are cheap to skip.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	var matches []match
	for i := range prefix {
		matches = append(matches, match{i, i})
	}
	middle, _ := myers(a[prefix:len(a)-suffix], b[prefix:len(b)-suffix], maxEditDistance)
	for _, m := range middle {
		matches = append(matches, match{m.a + prefix, m.b + prefix})
	}
	for i := range suffix {
		matches = append(matches, match{len(a) - suffix + i, len(b) - suffix + i})
	}
	// The end is a match closing the last hunk.
	matches = append(matches, match{len(a), len(b)})

	var prev match // the end of the previous match
	for _, m := range matches {
		markHunk(res, prev.a, m.a, prev.b, m.b)
		if m.a < len(a) && base[m.a] != cur[m.b] {
			res[m.b] = editor.LineWhitespace
		}
		prev = match{m.a + 1, m.b + 1}
	}
	return res
}

// markHunk marks the current lines [bFrom, bTo) replacing the base lines [aFrom, aTo).
func markHunk(res []editor.LineChange, aFrom, aTo, bFrom, bTo int) {
	deleted, inserted := aTo-aFrom, bTo-bFrom
	for i := range inserted {
		if i < deleted {
			res[bFrom+i] = editor.LineModified
		} else {
			res[bFrom+i] = editor.LineInserted
		}
	}
	if deleted <= inserted {
		return
	}
	// The lines deleted at the start have no line above.
	res[max(bTo-1, 0)] |= editor.LineDeletedBelow
}

// lineIDs returns the numbers identifying the lines of both versions: the
// lines differing only in white space get the same number.
func lineIDs(base, cur []string) (a, b []int) {
	ids := make(map[string]int, len(base))
	idsOf := func(lines []string) []int {
		res := make([]int, len(lines))
		for i, l := range lines {
			key := withoutSpace(l)
			id, ok := ids[key]
			if !ok {
				id = len(ids)
				ids[key] = id
			}
			res[i] = id
		}
		return res
	}
	return idsOf(base), idsOf(cur)
}

// withoutSpace returns s with all the white space removed.
func withoutSpace(s string) string {
	if strings.IndexFunc(s, unicode.IsSpace) == -1 {
		return s // Most lines have it, but the ones that don't need no copy.
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// match is a pair of equal lines: of the base version and of the current one.
type match struct{ a, b int }

// myers returns the longest common subsequence of a and b as the matched indices
// in the increasing order, with the Myers O(ND) algorithm. If more than maxD lines
// are to be inserted or deleted, it gives up and returns no matches and false.
func myers(a, b []int, maxD int) ([]match, bool) {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return nil, true
	}
	limit := min(n+m, maxD)
	// v[k+offset] is the furthest x reached on the diagonal k = x - y.
	offset := limit + 1
	v := make([]int, 2*limit+3)
	// trace[d] keeps the v of the diagonals -d..d before the step d, to backtrack.
	var trace [][]int
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int(nil), v[offset-d:offset+d+1]...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1] // down: an insertion
			} else {
				x = v[offset+k-1] + 1 // right: a deletion
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				return backtrack(trace, n, m), true
			}
		}
	}
	return nil, false
}

// backtrack follows the furthest paths saved by myers from the end to the start,
// collecting the diagonal moves: the matches.
func backtrack(trace [][]int, x, y int) []match {
	var res []match
	for d := len(trace) - 1; d >= 0; d-- {
		vd := trace[d] // the diagonals -d..d at index k+d
		k := x - y
		var prevX, prevY int
		if d > 0 {
			prevK := k - 1
			if k == -d || (k != d && vd[k-1+d] < vd[k+1+d]) {
				prevK = k + 1
			}
			prevX = vd[prevK+d]
			prevY = prevX - prevK
		}
		for x > prevX && y > prevY {
			x--
			y--
			res = append(res, match{x, y})
		}
		x, y = prevX, prevY
	}
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res
}
