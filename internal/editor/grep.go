package editor

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"rmazur.io/chernetka/internal/content"
)

const (
	maxGrepMatches  = 1000    // matches listed by a project search, it stops after them
	maxGrepFileSize = 4 << 20 // larger files are not searched: they are rarely sources
	binarySniffSize = 8 << 10 // the files with a NUL byte in the first bytes are binary
)

// compileGrepPattern compiles the project search pattern (Go regexp syntax).
// Like in ripgrep's smart case mode, a pattern without upper-case letters
// matches ignoring the case.
func compileGrepPattern(pattern string) (*regexp.Regexp, error) {
	if !hasUpperLiteral(pattern) {
		pattern = "(?i)" + pattern
	}
	return regexp.Compile(pattern)
}

// hasUpperLiteral reports whether the pattern has an upper-case letter that is matched
// literally: the escapes like \S or \p{Greek} don't count.
func hasUpperLiteral(pattern string) bool {
	for i := 0; i < len(pattern); {
		r, sz := utf8.DecodeRuneInString(pattern[i:])
		switch {
		case r == '\\' && i+1 < len(pattern):
			next := pattern[i+1]
			i += 2
			if (next == 'p' || next == 'P') && i < len(pattern) && pattern[i] == '{' {
				if end := strings.IndexByte(pattern[i:], '}'); end >= 0 {
					i += end + 1
				}
			}
			continue
		case unicode.IsUpper(r):
			return true
		}
		i += sz
	}
	return false
}

// grepSearch looks for the lines matching the pattern in a list of files.
type grepSearch struct {
	re *regexp.Regexp
	// overlay holds the text of the files with unsaved changes by their absolute paths:
	// it's searched instead of the file content.
	overlay map[string]string
	limit   int // the maximum number of matches
}

// run searches the files (absolute paths) in order, calling found with the matches of every
// file, none for most of them: it also tracks the progress. It stops when the limit of matches
// is reached, reporting it, or when ctx is done.
// Binary files, large files, and the files that cannot be read are skipped.
func (s *grepSearch) run(ctx context.Context, files []string, found func(items []ToolItem)) (limited bool) {
	total := 0
	for _, p := range files {
		if ctx.Err() != nil {
			return false
		}
		items := s.file(p, s.limit-total)
		total += len(items)
		found(items)
		if total >= s.limit {
			return true
		}
	}
	return false
}

// file returns up to limit matches in the file at path.
func (s *grepSearch) file(path string, limit int) []ToolItem {
	if text, ok := s.overlay[path]; ok {
		items, _ := s.read(path, strings.NewReader(text), limit)
		return items
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxGrepFileSize {
		return nil
	}
	items, _ := s.read(path, f, limit)
	return items
}

// read returns up to limit matches in the content of the file at path: one per line
// at the first match on it. Binary content has no matches.
func (s *grepSearch) read(path string, r io.Reader, limit int) ([]ToolItem, error) {
	br := bufio.NewReaderSize(r, binarySniffSize)
	head, err := br.Peek(binarySniffSize)
	if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
		return nil, err
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return nil, nil
	}

	var items []ToolItem
	scan := bufio.NewScanner(br)
	// The lines can be as long as the files are allowed to be.
	scan.Buffer(make([]byte, 0, 64<<10), maxGrepFileSize+1)
	for ln := 0; scan.Scan() && len(items) < limit; ln++ {
		line := bytes.TrimSuffix(scan.Bytes(), []byte{'\r'})
		m := s.re.FindIndex(line)
		if m == nil {
			continue
		}
		items = append(items, ToolItem{
			Location: Location{Path: path, Position: content.Position{Line: ln, Col: m[0]}},
			Text:     grepLineText(line, m[0]),
		})
	}
	return items, scan.Err()
}

const (
	maxGrepTextLead = 60  // bytes kept before the match in the shown text of a long line
	maxGrepText     = 300 // bytes of the line kept in the shown text
)

// grepLineText returns the text of the line to show with its match at the byte column col.
// The indentation is trimmed. A match far in a long line would be cut by the tool buffer,
// so the start of such a line is replaced with "…", as is the end of a long line.
func grepLineText(line []byte, col int) string {
	start := len(line) - len(bytes.TrimLeftFunc(line, unicode.IsSpace))
	start = min(start, col)
	if col-start > maxGrepTextLead {
		start = col - maxGrepTextLead/2
		for start < col && !utf8.RuneStart(line[start]) {
			start++
		}
	}
	end := len(line)
	if end-start > maxGrepText {
		end = start + maxGrepText
		for end > col && !utf8.RuneStart(line[end]) {
			end--
		}
	}
	var b strings.Builder
	if start > 0 && !isBlankBytes(line[:start]) {
		b.WriteString("…")
	}
	b.Write(line[start:end])
	if end < len(line) {
		b.WriteString("…")
	}
	return b.String()
}

// isBlankBytes reports whether b has only white space.
func isBlankBytes(b []byte) bool { return len(bytes.TrimLeftFunc(b, unicode.IsSpace)) == 0 }
