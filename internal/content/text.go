package content

import (
	"bufio"
	"errors"
	"io"
	"slices"
	"strings"
)

// TextLine is a text Line implementation.
type TextLine string

func (ti TextLine) String() string   { return string(ti) }
func (ti TextLine) MimeType() string { return MimeTypeTextPlain }
func (ti TextLine) Len() int         { return len(ti) }

func (ti TextLine) copy() Line { return ti }

const MimeTypeTextPlain = "text/plain"

type textLines []Line

func (tl textLines) Len() int      { return len(tl) }
func (tl textLines) Lines() []Line { return tl }

func (tl textLines) copy() Document {
	return textLines(slices.Clone(tl))
}

// ReadOnly makes an immutable Document from the provided string.
func ReadOnly(text string) Document {
	var doc textLines
	for str := range strings.SplitSeq(text, "\n") {
		doc = append(doc, TextLine(dropRN(str)))
	}
	return doc
}

// FullText implements the Document exposing a text file fully loaded in the memory.
type FullText textLines

// LoadFullText reads the input reader until the end, splitting it into lines at "\n"
// and dropping a "\r" before it.
// In the success scenario the input reader is fully consumed.
func LoadFullText(in io.Reader) (doc FullText, fingerprint string, err error) {
	hasher := newFingerprintHasher()
	r := bufio.NewReader(io.TeeReader(in, hasher))
	var end bool
	for !end {
		line, readError := r.ReadString('\n')
		end = errors.Is(readError, io.EOF)
		if readError != nil && !end {
			return nil, "", readError
		}
		line = dropRN(line)
		doc = append(doc, TextLine(line))
	}
	fingerprint = encodeFingerprint(hasher.Sum(nil))
	return
}

func (ft *FullText) Len() int      { return textLines(*ft).Len() }
func (ft *FullText) Lines() []Line { return textLines(*ft).Lines() }
func (ft *FullText) copy() Document {
	res := FullText(textLines(*ft).copy().(textLines))
	return &res
}

func (ft *FullText) Insert(pos int, lines ...Line) {
	*ft = slices.Insert(*ft, pos, lines...)
}
func (ft *FullText) Update(pos int, line Line) {
	(*ft)[pos] = line
}
func (ft *FullText) Delete(startPos, endPos int) {
	*ft = slices.Delete(*ft, startPos, endPos)
}

// Empty returns an implementation of an empty content.
func Empty() Document {
	ft := FullText{TextLine("")}
	return &ft
}

func dropRN(line string) string {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line
}
