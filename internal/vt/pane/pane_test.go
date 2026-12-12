package pane

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSplitCommand(t *testing.T) {
	argv := []string{"/usr/local/bin/che", "-root", "/src/my app", "main.go"}
	// tmux is split with the tmux package before, see Split.
	for _, tc := range []struct {
		name string
		env  map[string]string
		goos string
		tab  string
		dir  Direction
		want []string
	}{
		{
			name: "kitty",
			env:  map[string]string{"KITTY_WINDOW_ID": "7", "KITTY_LISTEN_ON": "unix:/tmp/kitty", "WEZTERM_PANE": "1"},
			tab:  "kitty-t4",
			want: []string{"kitty", "@", "--to", "unix:/tmp/kitty", "launch", "--type=window", "--location=vsplit",
				"--next-to=id:7", "--cwd=/src", "env", "CHE_TAB=kitty-t4", "/usr/local/bin/che", "-root", "/src/my app", "main.go"},
		},
		{
			name: "kitty down",
			env:  map[string]string{"KITTY_WINDOW_ID": "7", "KITTY_LISTEN_ON": "unix:/tmp/kitty"},
			dir:  Down,
			want: []string{"kitty", "@", "--to", "unix:/tmp/kitty", "launch", "--type=window", "--location=hsplit",
				"--next-to=id:7", "--cwd=/src", "env", "/usr/local/bin/che", "-root", "/src/my app", "main.go"},
		},
		{
			name: "wezterm",
			env:  map[string]string{"WEZTERM_PANE": "3", "TERM_PROGRAM": "WezTerm", "PATH": "/bin"},
			tab:  "wezterm-t1",
			dir:  Down,
			want: []string{"wezterm", "cli", "split-pane", "--pane-id", "3", "--bottom", "--cwd", "/src", "--",
				"env", "CHE_TAB=wezterm-t1", "PATH=/bin", "/usr/local/bin/che", "-root", "/src/my app", "main.go"},
		},
		{
			name: "windows terminal",
			env:  map[string]string{"WT_SESSION": "0b9c"},
			goos: "windows",
			tab:  "wt-0b9c",
			want: []string{"wt", "-w", "0", "split-pane", "-V", "-d", "/src",
				"cmd", "/c", "set", "CHE_TAB=wt-0b9c&&", "/usr/local/bin/che", "-root", "/src/my app", "main.go"},
		},
		{
			name: "ghostty",
			env:  map[string]string{"TERM_PROGRAM": "ghostty"},
			goos: "darwin",
			want: []string{"osascript"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := environment{getenv: func(key string) string { return tc.env[key] }, goos: tc.goos, tab: tc.tab, wd: "/src"}
			got, err := splitCommand(env, tc.dir, argv)
			if err != nil {
				t.Fatal("splitCommand:", err)
			}
			if diff := cmp.Diff(tc.want, got.argv); diff != "" {
				t.Errorf("argv mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSplitCommand_Unsupported(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		goos string
	}{
		{name: "unknown terminal", env: map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, goos: "darwin"},
		{name: "ghostty on linux", env: map[string]string{"TERM_PROGRAM": "ghostty"}, goos: "linux"},
		{name: "windows terminal in WSL", env: map[string]string{"WT_SESSION": "0b9c"}, goos: "linux"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := environment{getenv: func(key string) string { return tc.env[key] }, goos: tc.goos}
			if _, err := splitCommand(env, Right, []string{"che"}); !errors.Is(err, ErrUnsupported) {
				t.Errorf("splitCommand: %v, want ErrUnsupported", err)
			}
		})
	}

	env := environment{getenv: func(key string) string { return map[string]string{"KITTY_WINDOW_ID": "1"}[key] }}
	if _, err := splitCommand(env, Right, []string{"che"}); err == nil {
		t.Error("kitty without the remote control socket is used")
	}
}

func TestSplitCommand_WindowsTerminalSeparator(t *testing.T) {
	env := environment{getenv: func(key string) string { return map[string]string{"WT_SESSION": "x"}[key] }, goos: "windows"}
	got, err := splitCommand(env, Down, []string{"che", "a;b"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"wt", "-w", "0", "split-pane", "-H", "cmd", "/c", "che", `a\;b`}; !cmp.Equal(got.argv, want) {
		t.Errorf("argv = %q, want %q", got.argv, want)
	}
}

func TestSplitCommand_GhosttyScript(t *testing.T) {
	env := environment{
		getenv: func(key string) string { return map[string]string{"TERM_PROGRAM": "ghostty"}[key] },
		goos:   "darwin",
		tab:    `tab"1`,
	}
	got, err := splitCommand(env, Down, []string{"/Applications/my che", "it's"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`set tabID to "tab\"1"`,
		`{"CHE_TAB=" & tabID}`,
		`direction down`,
		`input text "'/Applications/my che' 'it'\\''s'" to newPane`,
	} {
		if !strings.Contains(got.stdin, want) {
			t.Errorf("script misses %s:\n%s", want, got.stdin)
		}
	}
}

func TestShellQuote(t *testing.T) {
	for _, s := range []string{"", "plain", "my dir", "it's", "''", "$HOME", "`date`", `a\b`, "x'; echo injected; '", "a\nb"} {
		out, err := exec.Command("sh", "-c", "printf %s "+shellQuote(s)).CombinedOutput()
		if err != nil {
			t.Errorf("%q: %s: %s", s, err, out)
			continue
		}
		if string(out) != s {
			t.Errorf("%s printed %q, want %q", shellQuote(s), out, s)
		}
	}
}
