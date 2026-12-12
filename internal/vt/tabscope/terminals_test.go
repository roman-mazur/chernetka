package tabscope

import (
	"errors"
	"strings"
	"testing"
)

// fakeTerminal answers the commands asking about the tabs.
type fakeTerminal map[string]string // command line -> output, a missing one fails

func (ft fakeTerminal) output(name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	out, ok := ft[line]
	if !ok {
		return nil, errors.New("unexpected command: " + line)
	}
	return []byte(out), nil
}

const kittyLs = `[{"id": 1, "tabs": [
	{"id": 2, "windows": [{"id": 3}]},
	{"id": 4, "windows": [{"id": 5}, {"id": 7}]}
]}]`

const weztermList = `[
	{"window_id": 0, "tab_id": 0, "pane_id": 0},
	{"window_id": 0, "tab_id": 1, "pane_id": 1},
	{"window_id": 0, "tab_id": 1, "pane_id": 3}
]`

func TestDetectTab(t *testing.T) {
	for _, tc := range []struct {
		name     string
		env      map[string]string
		tmux     string // the tmux window
		terminal fakeTerminal
		want     string
	}{
		{name: "unknown", want: "ghostty-tab"},
		{
			name: "tmux in kitty",
			env:  map[string]string{"KITTY_WINDOW_ID": "1"},
			tmux: "tmux-1234-@3",
			want: "tmux-1234-@3",
		},
		{
			name:     "kitty",
			env:      map[string]string{"KITTY_WINDOW_ID": "7", "KITTY_LISTEN_ON": "unix:/tmp/kitty"},
			terminal: fakeTerminal{"kitty @ --to unix:/tmp/kitty ls --match id:7": kittyLs},
			want:     "kitty-t4",
		},
		{
			name: "kitty without the remote control socket",
			env:  map[string]string{"KITTY_WINDOW_ID": "7"},
			want: "kitty-w7",
		},
		{
			name:     "kitty unknown window",
			env:      map[string]string{"KITTY_WINDOW_ID": "8", "KITTY_LISTEN_ON": "unix:/tmp/kitty"},
			terminal: fakeTerminal{"kitty @ --to unix:/tmp/kitty ls --match id:8": kittyLs},
			want:     "kitty-w8",
		},
		{
			name:     "wezterm",
			env:      map[string]string{"WEZTERM_PANE": "3", "TERM_PROGRAM": "WezTerm"},
			terminal: fakeTerminal{"wezterm cli list --format json": weztermList},
			want:     "wezterm-t1",
		},
		{
			name:     "wezterm bad output",
			env:      map[string]string{"WEZTERM_PANE": "3"},
			terminal: fakeTerminal{"wezterm cli list --format json": "oops"},
			want:     "wezterm-p3",
		},
		{
			name: "windows terminal",
			env:  map[string]string{"WT_SESSION": "0b9c8e2e-1f6a-4f5e-9a37-0f1c1f2b3c4d"},
			want: "wt-0b9c8e2e-1f6a-4f5e-9a37-0f1c1f2b3c4d",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := detectTab(terminal{
				getenv:  func(key string) string { return tc.env[key] },
				output:  tc.terminal.output,
				tmux:    func() string { return tc.tmux },
				ghostty: func() string { return "ghostty-tab" },
			})
			if got != tc.want {
				t.Errorf("detectTab() = %q, want %q", got, tc.want)
			}
		})
	}
}
