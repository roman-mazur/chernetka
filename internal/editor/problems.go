package editor

import (
	"fmt"
	"strings"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/code"
)

// showProblems lists the problems found in the open files in the tool buffer: the ones
// of the top buffer first, then the other buffers from the most recently used one.
// Without problems, the empty list is shown keeping the focus on the buffer,
// so pressing the key always shows that the problems were looked for.
func (e *Editor) showProblems() {
	var items []ToolItem
	for buf := range e.buffers() {
		dp, ok := FindExtData[DiagnosticsProvider](buf)
		if !ok || !buf.HoldsTextFile() {
			continue
		}
		for _, d := range dp.Diagnostics() {
			msg, _, _ := strings.Cut(d.Message, "\n")
			items = append(items, ToolItem{
				Location: Location{Path: buf.Path, Position: content.Position{Line: d.Line, Col: d.Col}},
				Text:     severityName(d.Severity) + ": " + msg,
			})
		}
	}
	title := fmt.Sprintf("problems (%d)", len(items))
	if len(items) == 0 {
		title = "no problems"
	}
	e.showTool(&ToolList{Title: title, Items: items, KeepFocus: len(items) == 0})
}

// severityName names the severity in the problems list.
func severityName(s code.Severity) string {
	if s == code.SeverityWarning {
		return "warning"
	}
	return "error"
}
