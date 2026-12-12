package main

import (
	"os"

	"rmazur.io/chernetka/internal/vt/pane"
)

// openMainEditor launches the main editor process in a new pane on the right
// with the arguments of che, see mainEditorArgs.
func openMainEditor(args []string) error {
	return pane.Split(pane.Right, append([]string{cheCommand()}, args...))
}

// launchImageViewer launches che-img in a new pane below.
func launchImageViewer() error {
	return pane.Split(pane.Down, []string{cheImgCommand()})
}

// launchCommandProxy launches the command proxy for the purpose in a new pane
// split in the given direction.
func launchCommandProxy(dir pane.Direction, purpose string) error {
	return pane.Split(dir, []string{cheCommand(), "-exeproxy", purpose})
}

// cheCommand returns the path of the running che: the new pane may resolve the commands
// with another PATH or in another directory.
func cheCommand() string {
	if exe, err := os.Executable(); err == nil {
		return exe
	}
	return os.Args[0]
}
