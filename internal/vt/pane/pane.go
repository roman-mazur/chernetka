// Package pane splits the terminal pane a process runs in to start another program next to it.
//
// The split is made by the multiplexer or the terminal found in the environment: tmux first,
// since it runs inside a terminal, then kitty (its remote control must listen on a socket:
// allow_remote_control and listen_on in kitty.conf), WezTerm, Windows Terminal, and Ghostty
// on macOS (via AppleScript). The program in the new pane gets the tab of the process
// in the tabscope.EnvVar environment variable, so the panes of a tab find each other,
// and the PATH of the process, so it finds the same tools.
package pane

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"rmazur.io/chernetka/internal/vt/tabscope"
	"rmazur.io/chernetka/internal/vt/tmux"
)

// Direction tells where the new pane goes.
type Direction string

const (
	Right Direction = "right" // the new pane is on the right
	Down  Direction = "down"  // the new pane is below
)

// ErrUnsupported is returned when no supported terminal is found.
var ErrUnsupported = errors.New("the terminal cannot split panes (supported: tmux, kitty, WezTerm, Windows Terminal, Ghostty on macOS)")

// EnvVars are the environment variables the terminals are detected with. A process
// without them never splits the panes of the user's terminal, like in tests.
var EnvVars = []string{
	"TMUX", "TMUX_PANE", "KITTY_WINDOW_ID", "KITTY_LISTEN_ON", "WEZTERM_PANE", "WT_SESSION", "TERM_PROGRAM",
}

// Split splits the pane of the process in the given direction and runs the program
// with its arguments (argv) in the new pane.
func Split(dir Direction, argv []string) error {
	if len(argv) == 0 {
		return errors.New("no program to run in the new pane")
	}
	tab := tabscope.ID()
	var tabEnv []string
	if tab != "" {
		tabEnv = []string{tabscope.EnvVar + "=" + tab}
	}
	// tmux is checked first: it runs inside the other terminals.
	if err := tmux.Split(string(dir), tabEnv, argv...); !errors.Is(err, tmux.ErrNotDetected) {
		return err
	}

	wd, _ := os.Getwd()
	l, err := splitCommand(environment{getenv: os.Getenv, goos: runtime.GOOS, tab: tab, wd: wd}, dir, argv)
	if err != nil {
		return err
	}
	cmd := exec.Command(l.argv[0], l.argv[1:]...)
	if l.stdin != "" {
		cmd.Stdin = strings.NewReader(l.stdin)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cannot split the pane with %s: %w, output: %s", l.argv[0], err, out)
	}
	return nil
}

// environment describes what the process knows about the terminal.
type environment struct {
	getenv func(string) string
	goos   string
	tab    string // see tabscope.ID
	wd     string // the working directory for the new pane
}

// launch is the command splitting the pane.
type launch struct {
	argv  []string
	stdin string
}

// splitCommand returns the command splitting the pane in the terminal found in the environment.
// tmux is handled by Split before.
func splitCommand(env environment, dir Direction, argv []string) (launch, error) {
	switch {
	case env.getenv("KITTY_WINDOW_ID") != "":
		return kittyCommand(env, dir, argv)
	case env.getenv("WEZTERM_PANE") != "":
		return weztermCommand(env, dir, argv), nil
	case env.getenv("WT_SESSION") != "" && env.goos == "windows":
		return windowsTerminalCommand(env, dir, argv), nil
	case env.getenv("TERM_PROGRAM") == "ghostty" && env.goos == "darwin":
		return ghosttyCommand(env, dir, argv), nil
	default:
		return launch{}, ErrUnsupported
	}
}

// withEnv runs the program with the tab ID and the PATH of the process: the terminals start
// the programs in the new panes with their own environment rather than the one of the process.
func withEnv(env environment, argv []string) []string {
	res := []string{"env"}
	if env.tab != "" {
		res = append(res, tabscope.EnvVar+"="+env.tab)
	}
	if path := env.getenv("PATH"); path != "" {
		res = append(res, "PATH="+path)
	}
	return append(res, argv...)
}

// kittyCommand launches a new kitty window next to the one of the process. The new window
// is placed as a split with the splits layout. kitty is controlled via its socket only:
// without it, kitty would answer via the terminal the editor reads.
func kittyCommand(env environment, dir Direction, argv []string) (launch, error) {
	listenOn := env.getenv("KITTY_LISTEN_ON")
	if listenOn == "" {
		return launch{}, errors.New("kitty remote control does not listen on a socket: set allow_remote_control and listen_on in kitty.conf")
	}
	location := "--location=vsplit"
	if dir == Down {
		location = "--location=hsplit"
	}
	res := []string{"kitty", "@", "--to", listenOn, "launch", "--type=window", location,
		"--next-to=id:" + env.getenv("KITTY_WINDOW_ID")}
	if env.wd != "" {
		res = append(res, "--cwd="+env.wd)
	}
	return launch{argv: append(res, withEnv(env, argv)...)}, nil
}

// weztermCommand splits the pane of the process with wezterm cli split-pane.
func weztermCommand(env environment, dir Direction, argv []string) launch {
	flag := "--right"
	if dir == Down {
		flag = "--bottom"
	}
	res := []string{"wezterm", "cli", "split-pane", "--pane-id", env.getenv("WEZTERM_PANE"), flag}
	if env.wd != "" {
		res = append(res, "--cwd", env.wd)
	}
	return launch{argv: append(append(res, "--"), withEnv(env, argv)...)}
}

// windowsTerminalCommand splits the focused pane of the current Windows Terminal window
// with wt split-pane. The program runs with cmd.exe that sets the tab ID first.
// wt treats ";" as a separator of its commands, so it's escaped.
func windowsTerminalCommand(env environment, dir Direction, argv []string) launch {
	flag := "-V"
	if dir == Down {
		flag = "-H"
	}
	res := []string{"wt", "-w", "0", "split-pane", flag}
	if env.wd != "" {
		res = append(res, "-d", env.wd)
	}
	res = append(res, "cmd", "/c")
	if env.tab != "" {
		// No space before && as it would become a part of the value.
		res = append(res, "set", tabscope.EnvVar+"="+env.tab+"&&")
	}
	for _, arg := range argv {
		res = append(res, strings.ReplaceAll(arg, ";", `\;`))
	}
	return launch{argv: res}
}

// ghosttyScript splits the focused pane of the tab with the ID given first (or the selected
// tab if it's not found), sets the variable given next to the tab ID, and types the command
// to the shell of the new pane.
const ghosttyScript = `
tell application "Ghostty"
    activate
    set targetTab to selected tab of front window
    set tabID to "%s"
    if tabID is not "" then
        repeat with w in windows
            repeat with t in tabs of w
                if id of t is tabID then set targetTab to t
            end repeat
        end repeat
    end if
    set currentTerm to focused terminal of targetTab
    set cfg to new surface configuration
    if tabID is not "" then set environment variables of cfg to {"%s=" & tabID}
    set newPane to split currentTerm direction %s with configuration cfg
    input text "%s" to newPane
    send key "enter" to newPane
end tell`

// ghosttyCommand splits the pane with Ghostty's AppleScript. Ghostty does not tell which pane
// the process runs in, so the focused pane of the process tab is split. The command is typed
// to the shell of the new pane, which keeps the pane open after the program exits.
func ghosttyCommand(env environment, dir Direction, argv []string) launch {
	words := make([]string, len(argv))
	for i, arg := range argv {
		words[i] = shellQuote(arg)
	}
	script := fmt.Sprintf(ghosttyScript,
		escapeAppleScript(env.tab), tabscope.EnvVar, dir, escapeAppleScript(strings.Join(words, " ")))
	return launch{argv: []string{"osascript"}, stdin: script}
}

// shellQuote quotes s as a single word for a POSIX shell: nothing is expanded inside
// the single quotes, and a single quote is closed, escaped, and reopened.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func escapeAppleScript(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
