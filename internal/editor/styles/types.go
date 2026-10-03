package styles

import (
	"image/color"

	"rmazur.io/chernetka/internal/content/code"
)

// TextStyle defines how the text is rendered in the terminal.
type TextStyle struct {
	Bold      bool
	Italic    bool
	Underline bool

	TextColor color.Color
	BgColor   color.Color
	// UnderlineColor is the color of the underline if Underline is set. The terminals
	// not supporting it underline with the text color.
	UnderlineColor color.Color
}

func ResolveTokenStyle(t code.TokenType) TextStyle {
	s := TextStyle{
		TextColor: DefaultColors.ColorForTokenType(t),
	}
	switch t {
	case code.TtKeyword, code.TtStrong, code.TtHeading:
		s.Bold = true
	case code.TtConstant, code.TtEmphasis:
		s.Italic = true
	default:
	}
	return s
}

type ColorTheme struct {
	Suggestion     color.Color
	LineSelected   color.Color
	LineSelectedBg color.Color
	TextSelected   color.Color
	TextSelectedBg color.Color
	LineAction     color.Color // marker of the lines that can be engaged
	SearchMatchBg  color.Color // search matches
	SearchCursorBg color.Color // the search match at the cursor
	Error          color.Color // marker of the lines with errors
	Warning        color.Color // marker of the lines with warnings
	LineInserted   color.Color // line number of a line added since the last commit
	LineModified   color.Color // line number of a line changed since the last commit
	LineWhitespace color.Color // line number of a line where only the white space changed
	LineDeleted    color.Color // underline of the line number above the deleted lines

	syntaxColors map[code.TokenType]color.Color
}

func (ct *ColorTheme) ColorForTokenType(t code.TokenType) color.Color {
	if ct.syntaxColors == nil {
		return nil
	}
	return ct.syntaxColors[t]
}
