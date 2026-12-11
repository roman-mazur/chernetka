package content_test

import (
	"fmt"
	"testing"

	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/content/observe"
)

func TestIsText(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  content.Document
		text bool
	}{
		{name: "text", doc: &content.FullText{content.TextLine("test")}, text: true},
		{name: "folder", doc: observe.LoadFolder(".", nil), text: false},
		{name: "empty", doc: content.Empty(), text: true},
		{name: "error", doc: &content.ErrorContent{Error: fmt.Errorf("test")}, text: false},
	} {
		if res := content.IsText(tc.doc); res != tc.text {
			t.Errorf("IsText() = %t, want %t", res, tc.text)
		}
	}
}
