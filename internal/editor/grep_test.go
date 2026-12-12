package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCompileGrepPattern(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		match   []string
		noMatch []string
	}{
		{pattern: "foo", match: []string{"foo", "FOO", "a Foo b"}},
		{pattern: "Foo", match: []string{"Foo"}, noMatch: []string{"foo", "FOO"}},
		{pattern: `\Sfoo`, match: []string{"xFOO"}},    // An escape is not a literal letter.
		{pattern: `\p{Greek}x`, match: []string{"αX"}}, // Nor is a class name.
		{pattern: `\p{Greek}X`, match: []string{"αX"}, noMatch: []string{"αx"}},
		{pattern: "привіт", match: []string{"ПРИВІТ"}},
		{pattern: "Привіт", noMatch: []string{"привіт"}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			re, err := compileGrepPattern(tc.pattern)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range tc.match {
				if !re.MatchString(s) {
					t.Errorf("%q does not match", s)
				}
			}
			for _, s := range tc.noMatch {
				if re.MatchString(s) {
					t.Errorf("%q matches", s)
				}
			}
		})
	}
	if _, err := compileGrepPattern("a("); err == nil {
		t.Error("invalid pattern is compiled")
	}
}

func TestGrepLineText(t *testing.T) {
	long := strings.Repeat("x", 100)
	for _, tc := range []struct {
		name, line string
		col        int
		want       string
	}{
		{name: "indentation", line: "\t  foo := 1", col: 3, want: "foo := 1"},
		{name: "match in indentation", line: "    foo", col: 1, want: "   foo"},
		{name: "plain", line: "foo", col: 0, want: "foo"},
		{name: "far match", line: long + "foo", col: 100, want: "…" + strings.Repeat("x", 30) + "foo"},
		{name: "far match after indentation", line: "\t\t" + long + "foo", col: 102, want: "…" + strings.Repeat("x", 30) + "foo"},
		{name: "long tail", line: "foo" + strings.Repeat("y", 400), col: 0, want: "foo" + strings.Repeat("y", maxGrepText-3) + "…"},
		{name: "rune boundary", line: strings.Repeat("ж", 50) + "foo", col: 100, want: "…" + strings.Repeat("ж", 15) + "foo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := grepLineText([]byte(tc.line), tc.col); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// grepTestFiles writes the files to a new directory and returns their absolute paths in order.
func grepTestFiles(t *testing.T, files ...string) (dir string, paths []string) {
	t.Helper()
	dir = t.TempDir()
	for i := 0; i < len(files); i += 2 {
		p := filepath.Join(dir, files[i])
		if err := os.WriteFile(p, []byte(files[i+1]), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return dir, paths
}

// locations formats the items as "file:line:col: text" with the base names of the files,
// 1-based lines and 0-based byte columns.
func locations(items []ToolItem) []string {
	var res []string
	for _, it := range items {
		res = append(res, fmt.Sprintf("%s:%d:%d: %s", filepath.Base(it.Path), it.Position.Line+1, it.Position.Col, it.Text))
	}
	return res
}

func TestGrepSearch(t *testing.T) {
	_, paths := grepTestFiles(t,
		"a.go", "package a\n\n\tfunc Foo() {}\r\nvar x = foo + foo\n",
		"bin", "foo\x00bar\n",
		"b.txt", "nothing\n",
		"big.txt", "foo"+strings.Repeat("\n", maxGrepFileSize),
		"c.txt", "last foo\n",
	)
	missing := filepath.Join(filepath.Dir(paths[0]), "missing")
	run := func(limit int, overlay map[string]string) ([]string, bool, int) {
		re, err := compileGrepPattern("foo")
		if err != nil {
			t.Fatal(err)
		}
		s := &grepSearch{re: re, overlay: overlay, limit: limit}
		var (
			items []ToolItem
			calls int
		)
		limited := s.run(context.Background(), append([]string{missing}, paths...), func(found []ToolItem) {
			items = append(items, found...)
			calls++
		})
		return locations(items), limited, calls
	}

	t.Run("matches", func(t *testing.T) {
		got, limited, calls := run(maxGrepMatches, nil)
		want := []string{
			"a.go:3:6: func Foo() {}", // Smart case, the indentation trimmed, \r dropped.
			"a.go:4:8: var x = foo + foo",
			"c.txt:1:5: last foo",
		}
		if !slices.Equal(got, want) || limited {
			t.Errorf("got %q, limited %t; want %q", got, limited, want)
		}
		if calls != 6 {
			t.Errorf("found is called %d times, want once per file", calls)
		}
	})

	t.Run("limit", func(t *testing.T) {
		got, limited, calls := run(2, nil)
		if len(got) != 2 || !limited || calls != 2 {
			t.Errorf("got %q, limited %t, %d calls", got, limited, calls)
		}
	})

	t.Run("overlay", func(t *testing.T) {
		got, _, _ := run(maxGrepMatches, map[string]string{
			paths[0]: "unsaved foo",
			paths[1]: "text foo", // Not binary anymore.
		})
		want := []string{"a.go:1:8: unsaved foo", "bin:1:5: text foo", "c.txt:1:5: last foo"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("canceled", func(t *testing.T) {
		re, _ := compileGrepPattern("foo")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		s := &grepSearch{re: re, limit: maxGrepMatches}
		s.run(ctx, paths, func([]ToolItem) { t.Error("canceled search goes on") })
	})
}

func TestGrepFiles(t *testing.T) {
	dir, paths := grepTestFiles(t, "a.txt", "a", "b.txt", "b")
	unsaved := filepath.Join(dir, "new.txt")
	got := grepFiles(dir, map[string]string{
		paths[0]:                  "changed",
		unsaved:                   "new",
		filepath.Join("/", "out"): "outside of the root",
	})
	slices.Sort(got)
	if want := []string{paths[0], paths[1], unsaved}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
