//go:build linux

package main

import (
	"os"

	"rmazur.io/chernetka/internal/vt/tabscope"
	"rmazur.io/chernetka/internal/vt/tmux"
)

// openMainEditor launches the main editor process in a new tmux pane.
// The main editor uses root as its project directory.
func openMainEditor(root, path string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return runInNewPane("right", exe, "-root", root, path)
}

// launchImageViewer launches che-img in a new tmux pane below.
func launchImageViewer() error {
	return runInNewPane("down", cheImgCommand())
}

// launchCommandProxy launches the command proxy for the purpose in a new tmux pane split in the given direction.
func launchCommandProxy(direction, purpose string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return runInNewPane(direction, exe, "-exeproxy", purpose)
}

// runInNewPane splits the tmux pane of the editor in the given direction and runs the command there.
// The new process knows the tab ID (see tabscope).
func runInNewPane(direction string, command ...string) error {
	var env []string
	if id := tabscope.ID(); id != "" {
		env = append(env, tabscope.EnvVar+"="+id)
	}
	return tmux.Split(direction, env, command...)
}
