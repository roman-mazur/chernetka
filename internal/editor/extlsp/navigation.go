package extlsp

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/editor/navigation"
)

// queryReq asks the server about the symbol at a position.
type queryReq struct {
	kind queryKind
	at   protocol.Position // the symbol position
	name string            // the identifier at the position, to title the results
}

// queryKind is what is asked about the symbol.
type queryKind int

const (
	queryDefinition queryKind = iota // go to the definition
	queryReferences                  // list the uses
	queryCallers                     // list the calls of the function
)

// queryTimeout is how long the server may look for the answer to a query:
// the references in a large workspace take a while to find.
const queryTimeout = 10 * time.Second

// answer asks the server the query of req and sends the answer to the editor.
// If the server fails, the query is only logged. If it finds nothing, an empty
// list is shown for the user to see the query is answered.
func (srv *server) answer(ctx context.Context, client lspClient, req syncReq) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()

	started := time.Now()
	q := req.query
	src := sourceLines{doc: req.bufData.docUri, docText: req.text}
	var err error
	switch q.kind {
	case queryDefinition:
		err = srv.goToDefinition(ctx, client, req, &src)
	case queryReferences:
		err = srv.listReferences(ctx, client, req, &src)
	case queryCallers:
		err = srv.listCallers(ctx, client, req, &src)
	}
	if err != nil {
		srv.le.Logf("%s at %d:%d failed: %s", q.kind, q.at.Line, q.at.Character, err)
		return
	}
	srv.le.Debugf("%s at %d:%d in %s", q.kind, q.at.Line, q.at.Character, time.Since(started).Round(time.Millisecond))
}

func (k queryKind) String() string {
	switch k {
	case queryDefinition:
		return "definition"
	case queryReferences:
		return "references"
	default:
		return "callers"
	}
}

// goToDefinition asks the server where the symbol at the position of req is
// defined and moves the editor there.
func (srv *server) goToDefinition(ctx context.Context, client lspClient, req syncReq, src *sourceLines) error {
	at := req.query.at
	locs, err := client.Definition(ctx, req.bufData.docUri, at.Line, at.Character)
	if err != nil {
		return err
	}
	if len(locs) == 0 {
		srv.le.Logf("no definition found at %d:%d", at.Line, at.Character)
		return nil
	}
	loc, err := src.location(locs[0].URI, locs[0].Range.Start)
	if err != nil {
		return err
	}
	req.editor.Send(&editor.GoTo{Location: navigation.Location{Path: loc.Path, Position: loc.Pos}})
	return nil
}

// listReferences lists the uses of the symbol at the position of req,
// including its declaration: the list shows where the symbol comes from too.
func (srv *server) listReferences(ctx context.Context, client lspClient, req syncReq, src *sourceLines) error {
	at := req.query.at
	locs, err := client.References(ctx, req.bufData.docUri, at.Line, at.Character, true)
	if err != nil {
		return err
	}
	items := make([]editor.ToolItem, 0, len(locs))
	for _, l := range locs {
		items = append(items, src.item(l.URI, l.Range.Start, ""))
	}
	src.sort(items)
	req.editor.Send(resultList("references", req.query.name, items))
	return nil
}

// listCallers lists the calls of the function at the position of req, with
// the name of the calling function before the line of every call.
func (srv *server) listCallers(ctx context.Context, client lspClient, req syncReq, src *sourceLines) error {
	at := req.query.at
	fns, err := client.PrepareCallHierarchy(ctx, req.bufData.docUri, at.Line, at.Character)
	if err != nil {
		return err
	}
	name := req.query.name
	var items []editor.ToolItem
	if len(fns) > 0 {
		name = fns[0].Name
		calls, err := client.IncomingCalls(ctx, fns[0])
		if err != nil {
			return err
		}
		for _, c := range calls {
			for _, r := range c.FromRanges {
				items = append(items, src.item(c.From.URI, r.Start, c.From.Name+" — "))
			}
		}
	}
	src.sort(items)
	req.editor.Send(resultList("callers", name, items))
	return nil
}

// resultList titles the items found for the symbol: like "references of Name (3)",
// or "no references of Name". The empty list keeps the focus on the buffer.
func resultList(what, name string, items []editor.ToolItem) *editor.ToolList {
	of := what
	if name != "" {
		of += " of " + name
	}
	if len(items) == 0 {
		return &editor.ToolList{Title: "no " + of, KeepFocus: true}
	}
	return &editor.ToolList{Title: fmt.Sprintf("%s (%d)", of, len(items)), Items: items}
}

// sourceLines reads the lines of the files the server points to, every file once.
// The document the query is about has the text the server has: the buffer may
// be edited since. The other files are read from the disk: the editor saves
// the buffers when it switches between them, so they are usually up to date.
type sourceLines struct {
	doc     uri.URI
	docText string
	files   map[uri.URI][]string
}

// lines returns the lines of the file.
func (sl *sourceLines) lines(u uri.URI) ([]string, error) {
	if lines, ok := sl.files[u]; ok {
		return lines, nil
	}
	text := sl.docText
	if u != sl.doc {
		data, err := os.ReadFile(u.Filename())
		if err != nil {
			return nil, err
		}
		text = string(data)
	}
	lines := strings.Split(text, "\n")
	if sl.files == nil {
		sl.files = make(map[uri.URI][]string)
	}
	sl.files[u] = lines
	return lines, nil
}

// location converts the LSP position in the file to the editor one.
// A line past the end of the file is kept as is, for the editor to clamp.
func (sl *sourceLines) location(u uri.URI, p protocol.Position) (editor.Location, error) {
	lines, err := sl.lines(u)
	if err != nil {
		return editor.Location{}, err
	}
	loc := editor.Location{Path: u.Filename(), Pos: content.Position{Line: int(p.Line)}}
	if loc.Pos.Line < len(lines) {
		loc.Pos.Col = byteOffset(lines[p.Line], p.Character)
	}
	return loc, nil
}

// item makes the item of the position in the file showing its line after the prefix.
// A file that cannot be read is still listed, without the line, at the start of the line.
func (sl *sourceLines) item(u uri.URI, p protocol.Position, prefix string) editor.ToolItem {
	loc, err := sl.location(u, p)
	if err != nil {
		loc = editor.Location{Path: u.Filename(), Pos: content.Position{Line: int(p.Line)}}
	}
	var line string
	if lines := sl.files[u]; loc.Pos.Line < len(lines) {
		line = strings.TrimFunc(lines[loc.Pos.Line], unicode.IsSpace)
	}
	return editor.ToolItem{Location: loc, Text: prefix + line}
}

// sort orders the items by their location, the ones in the document of the query first.
func (sl *sourceLines) sort(items []editor.ToolItem) {
	docPath := sl.doc.Filename()
	slices.SortStableFunc(items, func(a, b editor.ToolItem) int {
		if aDoc, bDoc := a.Path == docPath, b.Path == docPath; aDoc != bDoc {
			if aDoc {
				return -1
			}
			return 1
		}
		return cmp.Or(
			strings.Compare(a.Path, b.Path),
			cmp.Compare(a.Pos.Line, b.Pos.Line),
			cmp.Compare(a.Pos.Col, b.Pos.Col),
		)
	})
}

// identAround returns the identifier the byte offset col of line is in or right after.
func identAround(line string, col int) string {
	col = min(col, len(line))
	end := col + len(identLeading(line[col:]))
	return identTrailing(line[:end])
}

// identLeading returns the leading run of identifier characters of s.
func identLeading(s string) string {
	for i, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return s[:i]
		}
	}
	return s
}
