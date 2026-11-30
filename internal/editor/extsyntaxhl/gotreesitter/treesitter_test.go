package treesitter_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	treesitter "rmazur.io/chernetka/internal/editor/extsyntaxhl/gotreesitter"
	"rmazur.io/chernetka/internal/editor/extsyntaxhl/grammars/json"
)

func jsonLanguage(t *testing.T) *treesitter.Language {
	t.Helper()
	ptr, err := json.Language()
	if err != nil {
		t.Fatal(err)
	}
	return treesitter.NewLanguage(ptr)
}

func parse(t *testing.T, text string) (*treesitter.Parser, *treesitter.Tree) {
	t.Helper()
	p, err := treesitter.NewParser(jsonLanguage(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	tree := p.Parse([]byte(text), nil)
	if tree == nil {
		t.Fatal("no tree")
	}
	t.Cleanup(tree.Close)
	return p, tree
}

// captured returns the captures as name@row:column-row:column.
func captured(q *treesitter.Query, tree *treesitter.Tree, text string) []string {
	var res []string
	for c := range q.Captures(tree, []byte(text)) {
		res = append(res, fmt.Sprintf("%s@%d:%d-%d:%d",
			q.CaptureNames()[c.Index], c.Start.Row, c.Start.Column, c.End.Row, c.End.Column))
	}
	return res
}

func TestCaptures(t *testing.T) {
	const text = "{\"a\": 1,\n \"b\": 22}"
	_, tree := parse(t, text)
	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"all", `(number) @n (string) @s`, []string{"s@0:1-0:4", "n@0:6-0:7", "s@1:1-1:4", "n@1:6-1:8"}},
		{"match", `((number) @n (#match? @n "^2+$"))`, []string{"n@1:6-1:8"}},
		{"eq", `((number) @n (#eq? @n "1"))`, []string{"n@0:6-0:7"}},
		{"both", `((number) @n (#match? @n "1") (#eq? @n "22"))`, nil},
		// A match that fails its predicate returns none of its captures.
		{"other capture", `((pair key: (_) @k value: (_) @v) (#eq? @v "22"))`, []string{"k@1:1-1:4", "v@1:6-1:8"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := treesitter.NewQuery(jsonLanguage(t), tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if got := captured(q, tree, text); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			for range q.Captures(tree, []byte(text)) {
				break
			}
		})
	}
}

func TestNewQueryError(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{"(number) @n\n(nope) @x", `line 2: unknown node type at "nope) @x"`},
		{"(number", "line 1: syntax error"},
		{"(pair nope: (_))", "unknown field"},
		{`((number) @n (#eq? @x "1"))`, "unknown capture"},
		{"(number (string))", "impossible pattern"},
		{"(number) @n\n((number) @n (#not-eq? @n \"1\"))", "line 2: predicate #not-eq? is not supported"},
		{`((number) @n (#set! a "b"))`, "#set! is not supported"},
		{`((number) @n (#eq? @n @n))`, "must have a capture and a string"},
		{`((number) @n (#match? @n))`, "must have a capture and a string"},
		{`((number) @n (#match? @n "("))`, "missing closing )"},
	} {
		_, err := treesitter.NewQuery(jsonLanguage(t), tc.query)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.query, err, tc.want)
		}
	}
}

func TestParse(t *testing.T) {
	for text, hasError := range map[string]bool{"": false, "[1]": false, "[1": true} {
		if _, tree := parse(t, text); tree.HasError() != hasError {
			t.Errorf("%q: HasError is %t", text, !hasError)
		}
	}
}

func TestParseEdited(t *testing.T) {
	p, old := parse(t, "[1, 2]")
	const text = "[1,\n 2]"
	old.Edit(treesitter.Edit{
		StartByte: 3, OldEndByte: 3, NewEndByte: 4,
		StartPosition:  treesitter.Point{Column: 3},
		OldEndPosition: treesitter.Point{Column: 3},
		NewEndPosition: treesitter.Point{Row: 1},
	})
	tree := p.Parse([]byte(text), old)
	defer tree.Close()
	q, err := treesitter.NewQuery(jsonLanguage(t), "(number) @n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"n@0:1-0:2", "n@1:1-1:2"}
	if got := captured(q, tree, text); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCapturesIn(t *testing.T) {
	const text = "[1,\n 2,\n 3]"
	_, tree := parse(t, text)
	q, err := treesitter.NewQuery(jsonLanguage(t), "(number) @n")
	if err != nil {
		t.Fatal(err)
	}
	r := treesitter.Range{Start: treesitter.Point{Row: 1}, End: treesitter.Point{Row: 2}}
	var got []string
	for c := range q.CapturesIn(tree, []byte(text), r) {
		got = append(got, fmt.Sprintf("%d:%d", c.Start.Row, c.Start.Column))
	}
	if want := []string{"1:1"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestChangedRanges(t *testing.T) {
	p, old := parse(t, "[1,\n 2]")
	// "2" becomes "{}", changing the syntax of the second line only.
	old.Edit(treesitter.Edit{
		StartByte: 5, OldEndByte: 6, NewEndByte: 7,
		StartPosition:  treesitter.Point{Row: 1, Column: 1},
		OldEndPosition: treesitter.Point{Row: 1, Column: 2},
		NewEndPosition: treesitter.Point{Row: 1, Column: 3},
	})
	tree := p.Parse([]byte("[1,\n {}]"), old)
	defer tree.Close()
	got := tree.ChangedRanges(old)
	if len(got) == 0 {
		t.Fatal("no changed ranges")
	}
	for _, r := range got {
		if r.Start.Row != 1 || r.End.Row != 1 {
			t.Errorf("changed range %+v is not on the second line", r)
		}
	}
}

func TestNode(t *testing.T) {
	_, tree := parse(t, "[1,\n 22]")
	root := tree.RootNode()
	if n := root.ChildCount(); n != 1 {
		t.Fatalf("the document has %d children, want 1", n)
	}
	array := root.Child(0)
	var got []string
	for i := range array.ChildCount() {
		c := array.Child(i)
		got = append(got, fmt.Sprintf("%d:%d-%d:%d", c.Start().Row, c.Start().Column, c.End().Row, c.End().Column))
	}
	want := []string{"0:0-0:1", "0:1-0:2", "0:2-0:3", "1:1-1:3", "1:3-1:4"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
