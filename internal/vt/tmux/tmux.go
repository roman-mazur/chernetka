// Package tmux controls the tmux server the process runs in.
package tmux

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// ErrNotDetected is returned when the process does not run in a tmux pane.
var ErrNotDetected = errors.New("not in a tmux pane")

// pane returns the ID of the tmux pane the process runs in.
// A terminal started from a tmux pane inherits the tmux variables, but it overrides TERM_PROGRAM,
// which tmux sets since 3.2.
func pane() (string, error) {
	id := os.Getenv("TMUX_PANE")
	if os.Getenv("TERM_PROGRAM") != "tmux" || os.Getenv("TMUX") == "" || id == "" {
		return "", ErrNotDetected
	}
	return id, nil
}

// run executes a tmux command. The client finds the server with the TMUX variable.
func run(args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("tmux %s: %w, output: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// WindowID identifies the tmux window of the process among the windows of all the tmux servers.
func WindowID() (string, error) {
	p, err := pane()
	if err != nil {
		return "", err
	}
	// The window IDs are unique in a server only.
	return run("display-message", "-p", "-t", p, "tmux-#{pid}-#{window_id}")
}

// Split splits the pane of the process in the direction, "right" or "down", and runs the command there.
// The command is executed directly, not with a shell, in the working directory of the process,
// with its PATH and the additional environment variables. The new pane is closed when the command exits.
func Split(direction string, env []string, command ...string) error {
	p, err := pane()
	if err != nil {
		return err
	}
	if len(command) == 0 {
		return errors.New("no command to run in a new tmux pane")
	}

	args := []string{"split-window", "-t", p}
	switch direction {
	case "right":
		args = append(args, "-h")
	case "down":
		args = append(args, "-v")
	default:
		return fmt.Errorf("unknown split direction %q", direction)
	}
	if wd, err := os.Getwd(); err == nil {
		args = append(args, "-c", escapeFormat(wd))
	}
	// Otherwise, the command gets the variables the tmux server was started with.
	for _, kv := range append([]string{"PATH=" + os.Getenv("PATH")}, env...) {
		args = append(args, "-e", kv)
	}
	if len(command) == 1 {
		// tmux passes a single argument to a shell.
		command = []string{"env", command[0]}
	}
	args = append(args, "--")
	args = append(args, command...)
	// tmux takes a semicolon ending an argument as a command separator, unless it's escaped.
	for i, a := range args {
		if s, ok := strings.CutSuffix(a, ";"); ok {
			args[i] = s + `\;`
		}
	}
	_, err = run(args...)
	return err
}

// escapeFormat escapes the text for the tmux options that are expanded as formats.
func escapeFormat(s string) string {
	return strings.ReplaceAll(s, "#", "##")
}
