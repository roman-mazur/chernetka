package main

import (
	_ "embed"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/change"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/editor/input"
)

// helpExt handles the "?" key in review mode to display the help data available also
// as Go package documentation.
type helpExt struct{}

//go:generate bash ./docgen.sh

func (*helpExt) HandleKey(loop editor.Sender, buf *editor.Buffer, k input.Key) (handled bool) {
	if buf.Mode() != editor.ModeReview {
		return false
	}
	if k != input.Rune('?') {
		return false
	}
	go loop.Send(&editor.OpenContent{Content: content.ReadOnly(helpContent)})
	return true
}

//go:embed data/help.txt
var helpContent string

func (*helpExt) ID() string { return "rmazur.io/chernetka/cmd/che/help" }

func (*helpExt) AfterEdit(loop editor.Sender, buf *editor.Buffer, changes []change.Item) {}

func (he *helpExt) MakeBufferData(loop editor.Sender, buf *editor.Buffer) editor.BufferExtData {
	return he
}
