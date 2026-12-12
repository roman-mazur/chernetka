package tabscope

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"time"

	"rmazur.io/chernetka/internal/vt/tmux"
)

// terminalTab identifies the tab of the terminal the process runs in.
func terminalTab() string {
	return detectTab(terminal{
		getenv: os.Getenv,
		output: commandOutput,
		tmux: func() string {
			id, _ := tmux.WindowID()
			return id
		},
		ghostty: ghosttyTab,
	})
}

// terminal is how the tab is found out.
type terminal struct {
	getenv  func(string) string
	output  func(name string, args ...string) ([]byte, error) // runs a command asking the terminal
	tmux    func() string                                     // the tmux window, "" outside tmux
	ghostty func() string                                     // the selected Ghostty tab, "" outside Ghostty
}

// commandOutput runs a command asking the terminal about its tabs.
// The terminal may hang, so the command is not waited for long.
func commandOutput(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}

// detectTab identifies the tab in the multiplexer or the terminal found in the environment:
// a multiplexer like tmux runs inside a terminal, so it's checked first.
// The terminals that can be asked about the tabs of their panes are asked,
// the tabs of the others are identified by the pane the process starts in.
// The IDs start with the name of the terminal, except for Ghostty, whose tab ID
// is used to find the tab with AppleScript.
func detectTab(t terminal) string {
	if id := t.tmux(); id != "" {
		return id
	}
	switch {
	case t.getenv("KITTY_WINDOW_ID") != "":
		return kittyTab(t.getenv("KITTY_WINDOW_ID"), t.getenv("KITTY_LISTEN_ON"), t.output)
	case t.getenv("WEZTERM_PANE") != "":
		return weztermTab(t.getenv("WEZTERM_PANE"), t.output)
	case t.getenv("WT_SESSION") != "":
		// Windows Terminal cannot be asked: WT_SESSION is set for each pane.
		return "wt-" + t.getenv("WT_SESSION")
	default:
		return t.ghostty()
	}
}

// kittyTab asks kitty for the tab of the window. kitty is only asked via the socket
// of its remote control: without it, kitty would answer via the terminal the editor reads.
func kittyTab(window, listenOn string, output func(string, ...string) ([]byte, error)) string {
	fallback := "kitty-w" + window
	if listenOn == "" {
		return fallback
	}
	out, err := output("kitty", "@", "--to", listenOn, "ls", "--match", "id:"+window)
	if err != nil {
		return fallback
	}
	var osWindows []struct {
		Tabs []struct {
			ID      int `json:"id"`
			Windows []struct {
				ID int `json:"id"`
			} `json:"windows"`
		} `json:"tabs"`
	}
	if json.Unmarshal(out, &osWindows) != nil {
		return fallback
	}
	for _, osw := range osWindows {
		for _, tab := range osw.Tabs {
			for _, w := range tab.Windows {
				if strconv.Itoa(w.ID) == window {
					return "kitty-t" + strconv.Itoa(tab.ID)
				}
			}
		}
	}
	return fallback
}

// weztermTab asks WezTerm for the tab of the pane.
func weztermTab(pane string, output func(string, ...string) ([]byte, error)) string {
	fallback := "wezterm-p" + pane
	out, err := output("wezterm", "cli", "list", "--format", "json")
	if err != nil {
		return fallback
	}
	var panes []struct {
		PaneID int `json:"pane_id"`
		TabID  int `json:"tab_id"`
	}
	if json.Unmarshal(out, &panes) != nil {
		return fallback
	}
	for _, p := range panes {
		if strconv.Itoa(p.PaneID) == pane {
			return "wezterm-t" + strconv.Itoa(p.TabID)
		}
	}
	return fallback
}
