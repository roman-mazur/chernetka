//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"rmazur.io/chernetka/internal/vt/tabscope"
)

// openMainEditor interacts with the terminal to launch the main editor process in a new pane
// with the arguments of che, see mainEditorArgs.
func openMainEditor(args []string) error {
	words := []string{shellQuote(os.Args[0])}
	for _, a := range args {
		words = append(words, shellQuote(a))
	}
	return runInNewPane("right", strings.Join(words, " "))
}

// launchImageViewer interacts with the terminal to launch che-img in a new pane below.
func launchImageViewer() error {
	return runInNewPane("down", shellQuote(cheImgCommand()))
}

// launchCommandProxy interacts with the terminal to launch the command proxy for the purpose in a new pane
// split in the given direction.
func launchCommandProxy(direction, purpose string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return runInNewPane(direction, fmt.Sprintf("%s -exeproxy %s", shellQuote(exe), shellQuote(purpose)))
}

// runInNewPane splits the focused terminal pane of the editor's tab in the given direction
// and runs the command there. The new pane's shell knows the tab ID (see tabscope).
func runInNewPane(direction, command string) error {
	const appleScript = `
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

	cmd := exec.Command("osascript")
	fullScript := fmt.Sprintf(appleScript,
		escapeAppleScript(tabscope.ID()), tabscope.EnvVar, direction, escapeAppleScript(command))
	cmd.Stdin = strings.NewReader(fullScript)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("could not run in a new pane: %w, output: %s, script: %s", err, string(out), fullScript)
	}
	return nil
}

func escapeAppleScript(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
