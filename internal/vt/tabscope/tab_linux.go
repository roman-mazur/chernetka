//go:build linux

package tabscope

import "rmazur.io/chernetka/internal/vt/tmux"

// terminalTab returns the tmux window the process runs in. Other terminals are not supported.
func terminalTab() string {
	id, err := tmux.WindowID()
	if err != nil {
		return ""
	}
	return id
}
