package extgit

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rmazur.io/chernetka/internal/editor"
)

const (
	unch = editor.LineUnchanged
	ins  = editor.LineInserted
	mod  = editor.LineModified
	ws   = editor.LineWhitespace
	del  = editor.LineDeletedBelow
)

func TestLineChanges(t *testing.T) {
	for _, tc := range []struct {
		name      string
		base, cur string
		want      []editor.LineChange
	}{
		{name: "same", base: "a\nb\nc", cur: "a\nb\nc", want: []editor.LineChange{unch, unch, unch}},
		{name: "inserted in the middle", base: "a\nc", cur: "a\nb\nc", want: []editor.LineChange{unch, ins, unch}},
		{name: "inserted at the start", base: "b\nc", cur: "a\nb\nc", want: []editor.LineChange{ins, unch, unch}},
		{name: "appended", base: "a\nb", cur: "a\nb\nc\nd", want: []editor.LineChange{unch, unch, ins, ins}},
		{name: "modified", base: "a\nb\nc", cur: "a\nB\nc", want: []editor.LineChange{unch, mod, unch}},
		{name: "white space", base: "a\nb c\nd", cur: "a\n\tb  c \nd", want: []editor.LineChange{unch, ws, unch}},
		{name: "blank line indented", base: "a\n\nb", cur: "a\n  \nb", want: []editor.LineChange{unch, ws, unch}},
		{name: "deleted in the middle", base: "a\nb\nc", cur: "a\nc", want: []editor.LineChange{unch | del, unch}},
		{name: "deleted at the start", base: "a\nb\nc", cur: "b\nc", want: []editor.LineChange{unch | del, unch}},
		{name: "deleted at the end", base: "a\nb\nc", cur: "a\nb", want: []editor.LineChange{unch, unch | del}},
		{name: "all deleted", base: "a\nb", cur: "", want: []editor.LineChange{mod | del}},
		{name: "from empty", base: "", cur: "a\nb", want: []editor.LineChange{mod, ins}},
		{
			name: "modified more than replaced",
			base: "a\nb\nz", cur: "a\nB1\nB2\nz",
			want: []editor.LineChange{unch, mod, ins, unch},
		},
		{
			name: "replaced fewer lines",
			base: "a\nb1\nb2\nb3\nz", cur: "a\nB\nz",
			want: []editor.LineChange{unch, mod | del, unch},
		},
		{
			name: "several hunks",
			base: "1\n2\n3\n4\n5\n6\n7", cur: "0\n1\n3\n4\nfour\n5\n 6\n7\n8",
			want: []editor.LineChange{ins, unch | del, unch, unch, ins, unch, ws, unch, ins},
		},
		{
			name: "moved line",
			base: "a\nb\nc\nd", cur: "b\nc\nd\na",
			want: []editor.LineChange{unch | del, unch, unch, ins},
		},
		{
			name: "repeated lines",
			base: "}\n}\n}", cur: "}\nx\n}\n}",
			want: []editor.LineChange{unch, ins, unch, unch},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := lineChanges(strings.Split(tc.base, "\n"), strings.Split(tc.cur, "\n"))
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestMyers checks the matches are a common subsequence of the longest length,
// comparing it with the dynamic programming solution on random inputs.
func TestMyers(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	randomSeq := func() []int {
		res := make([]int, rnd.IntN(30))
		for i := range res {
			res[i] = rnd.IntN(4)
		}
		return res
	}
	for i := range 500 {
		a, b := randomSeq(), randomSeq()
		matches, ok := myers(a, b, len(a)+len(b))
		if !ok {
			t.Fatalf("%d: no result", i)
		}
		prev := match{-1, -1}
		for _, m := range matches {
			if m.a <= prev.a || m.b <= prev.b || a[m.a] != b[m.b] {
				t.Fatalf("%d: %v %v: bad matches %v", i, a, b, matches)
			}
			prev = m
		}
		if want := lcsLen(a, b); len(matches) != want {
			t.Errorf("%d: %v %v: %d matches, want %d", i, a, b, len(matches), want)
		}
	}
}

// lcsLen returns the length of the longest common subsequence.
func lcsLen(a, b []int) int {
	prev, cur := make([]int, len(b)+1), make([]int, len(b)+1)
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				cur[j+1] = prev[j] + 1
			} else {
				cur[j+1] = max(cur[j], prev[j+1])
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func TestMyers_Limit(t *testing.T) {
	if _, ok := myers([]int{1, 2, 3}, []int{4, 5, 6}, 5); ok {
		t.Error("the diff over the limit succeeded")
	}
	// Over the limit, the middle is one modified hunk.
	var base, cur []string
	for i := range 2 * maxEditDistance {
		base = append(base, "base"+strconv.Itoa(i))
		cur = append(cur, "cur"+strconv.Itoa(i))
	}
	cur = append([]string{"base0"}, cur...)
	got := lineChanges(base, cur)
	if got[0] != unch || got[1] != mod || got[len(got)-1] != ins {
		t.Errorf("got %v... %v", got[:2], got[len(got)-1])
	}
}

func BenchmarkLineChanges(b *testing.B) {
	var base []string
	for i := range 10000 {
		base = append(base, "\tline number "+strconv.Itoa(i))
	}
	cur := slices.Clone(base)
	for i := 100; i < len(cur); i += 500 {
		cur[i] = "changed"
	}
	cur = slices.Insert(cur, 5000, "inserted", "lines")
	for b.Loop() {
		lineChanges(base, cur)
	}
}
