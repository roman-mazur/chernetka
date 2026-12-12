package extlsp

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor"
)

// navigationFiles makes a workspace with other.go saved and returns the paths
// of main.go, the buffer to open with mainText, and other.go.
func navigationFiles(t *testing.T) (main, other string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	other = filepath.Join(dir, "other.go")
	if err := os.WriteFile(other, []byte("package main\n\nfunc bar() {\n\t/* 語 */ foo()\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "main.go"), other
}

// mainText is the unsaved text of main.go: the server must see it.
const mainText = "package main\n\nfunc foo() {}\n\nvar x = foo()\n"

// fooCall is where foo is called in mainText, and the cursor is when the results are asked for.
var fooCall = content.Position{Line: 4, Col: len("var x = f")}

func lspRange(line, char uint32) protocol.Range {
	p := protocol.Position{Line: line, Character: char}
	return protocol.Range{Start: p, End: p}
}

// postedList waits for the list the integration sends to the editor.
func postedList(t *testing.T, h *editor.TestHarness) *editor.ToolList {
	t.Helper()
	select {
	case cmd := <-h.Commands():
		tl, ok := cmd.(*editor.ToolList)
		if !ok {
			t.Fatalf("posted %T, want *editor.ToolList", cmd)
		}
		return tl
	case <-time.After(2 * time.Second):
		t.Fatal("no list posted")
		return nil
	}
}

func TestIntegration_FindReferences(t *testing.T) {
	main, other := navigationFiles(t)
	// The UTF-16 column in other.go is converted with its text.
	otherCall := editor.Location{Path: other, Position: content.Position{Line: 3, Col: len("\t/* 語 */ ")}}

	for _, tc := range []struct {
		name       string
		references []protocol.Location
		want       *editor.ToolList
	}{
		{
			name: "sorted with the current file first",
			references: []protocol.Location{
				{URI: uri.File(other), Range: lspRange(3, 9)},
				{URI: uri.File(main), Range: lspRange(4, 8)},
				{URI: uri.File(main), Range: lspRange(2, 5)},
			},
			want: &editor.ToolList{Title: "references of foo (3)", Items: []editor.ToolItem{
				{Location: editor.Location{Path: main, Position: content.Position{Line: 2, Col: 5}}, Text: "func foo() {}"},
				{Location: editor.Location{Path: main, Position: content.Position{Line: 4, Col: 8}}, Text: "var x = foo()"},
				{Location: otherCall, Text: "/* 語 */ foo()"},
			}},
		},
		{
			name: "missing file is listed without its line",
			references: []protocol.Location{
				{URI: uri.File(filepath.Join(filepath.Dir(main), "gone.go")), Range: lspRange(1, 3)},
			},
			want: &editor.ToolList{Title: "references of foo (1)", Items: []editor.ToolItem{
				{Location: editor.Location{Path: filepath.Join(filepath.Dir(main), "gone.go"), Position: content.Position{Line: 1}}},
			}},
		},
		{
			name: "nothing found",
			want: &editor.ToolList{Title: "no references of foo", KeepFocus: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeLSP{references: tc.references}
			var le Integration
			h, _, data := newBuffer(t, &le, fake, "main.go", mainText)

			data.FindReferences(h.Editor, fooCall)
			if got := postedList(t, h); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("list %+v, want %+v", got, tc.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if want := []protocol.Position{{Line: 4, Character: 9}}; !reflect.DeepEqual(fake.referencedAt, want) {
				t.Errorf("references asked at %v, want %v", fake.referencedAt, want)
			}
		})
	}
}

func TestIntegration_FindCallers(t *testing.T) {
	main, other := navigationFiles(t)
	for _, tc := range []struct {
		name      string
		functions []protocol.CallHierarchyItem
		callers   []protocol.CallHierarchyIncomingCall
		want      *editor.ToolList
	}{
		{
			name:      "call sites",
			functions: []protocol.CallHierarchyItem{{Name: "foo", URI: uri.File(main)}},
			callers: []protocol.CallHierarchyIncomingCall{
				{
					From:       protocol.CallHierarchyItem{Name: "bar", URI: uri.File(other)},
					FromRanges: []protocol.Range{lspRange(3, 9)},
				},
				{
					From:       protocol.CallHierarchyItem{Name: "init", URI: uri.File(main)},
					FromRanges: []protocol.Range{lspRange(4, 8)},
				},
			},
			want: &editor.ToolList{Title: "callers of foo (2)", Items: []editor.ToolItem{
				{Location: editor.Location{Path: main, Position: content.Position{Line: 4, Col: 8}}, Text: "init — var x = foo()"},
				{Location: editor.Location{Path: other, Position: content.Position{Line: 3, Col: len("\t/* 語 */ ")}}, Text: "bar — /* 語 */ foo()"},
			}},
		},
		{
			name:      "not called",
			functions: []protocol.CallHierarchyItem{{Name: "foo", URI: uri.File(main)}},
			want:      &editor.ToolList{Title: "no callers of foo", KeepFocus: true},
		},
		{
			name: "not a function",
			want: &editor.ToolList{Title: "no callers of foo", KeepFocus: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeLSP{functions: tc.functions, callers: tc.callers}
			var le Integration
			h, _, data := newBuffer(t, &le, fake, "main.go", mainText)

			data.FindCallers(h.Editor, fooCall)
			if got := postedList(t, h); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("list %+v, want %+v", got, tc.want)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if want := len(tc.functions); len(fake.calledItems) != want {
				t.Errorf("incoming calls asked for %q, want %d items", fake.calledItems, want)
			}
		})
	}
}

func TestIdentAround(t *testing.T) {
	for _, tc := range []struct {
		line string
		col  int
		want string
	}{
		{"var x = foo()", len("var x = f"), "foo"},
		{"var x = foo()", len("var x = "), "foo"},
		{"var x = foo()", len("var x = foo"), "foo"}, // right after
		{"var x = foo()", len("var x ="), ""},
		{"a.Bär_1(", len("a.B"), "Bär_1"},
		{"x", 5, "x"},
	} {
		if got := identAround(tc.line, tc.col); got != tc.want {
			t.Errorf("identAround(%q, %d) = %q, want %q", tc.line, tc.col, got, tc.want)
		}
	}
}
