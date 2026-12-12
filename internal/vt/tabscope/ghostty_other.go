//go:build !darwin

package tabscope

// ghosttyTab does not know how to talk to Ghostty on this platform.
func ghosttyTab() string { return "" }
