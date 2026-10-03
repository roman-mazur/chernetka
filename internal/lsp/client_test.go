package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/pkg/fakenet"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// TestClient_RoundTrip stands up an in-memory JSON-RPC peer that plays the
// role of a language server, then drives the Client through its full lifecycle.
func TestClient_RoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, serverConn := pipeConns(t)

	// Bring up the fake server: log incoming methods and reply with canned data.
	var (
		initialized = make(chan struct{})
		opened      = make(chan string, 1)
		changed     = make(chan json.RawMessage, 1)
	)
	serverConn.Go(ctx, jsonrpc2.ReplyHandler(func(ctx context.Context, reply jsonrpc2.Replier, req jsonrpc2.Request) error {
		switch req.Method() {
		case protocol.MethodInitialize:
			return reply(ctx, &protocol.InitializeResult{}, nil)
		case protocol.MethodInitialized:
			close(initialized)
			return reply(ctx, nil, nil)
		case protocol.MethodTextDocumentDidOpen:
			var p protocol.DidOpenTextDocumentParams
			_ = jsonrpc2DecodeParams(req, &p)
			opened <- p.TextDocument.Text
			return reply(ctx, nil, nil)
		case protocol.MethodTextDocumentDidChange:
			changed <- req.Params()
			return reply(ctx, nil, nil)
		case protocol.MethodTextDocumentCompletion:
			return reply(ctx, &protocol.CompletionList{
				Items: []protocol.CompletionItem{{Label: "Println", InsertText: "Println"}},
			}, nil)
		case protocol.MethodTextDocumentSignatureHelp:
			var p protocol.SignatureHelpParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Position.Line != 3 {
				return reply(ctx, nil, fmt.Errorf("unexpected params %+v (%v)", p, err))
			}
			if p.Position.Character == 0 {
				return reply(ctx, nil, nil) // Not in a call.
			}
			return reply(ctx, &protocol.SignatureHelp{
				Signatures: []protocol.SignatureInformation{{
					Label:      "Itoa(i int) string",
					Parameters: []protocol.ParameterInformation{{Label: "i int"}},
				}},
			}, nil)
		case protocol.MethodTextDocumentDefinition:
			var p protocol.DefinitionParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Position.Line != 2 || p.Position.Character != 5 {
				return reply(ctx, nil, fmt.Errorf("unexpected params %+v (%v)", p, err))
			}
			// A single location, not a list.
			return reply(ctx, &protocol.Location{
				URI:   uri.File("/tmp/y.go"),
				Range: protocol.Range{Start: protocol.Position{Line: 7, Character: 5}, End: protocol.Position{Line: 7, Character: 6}},
			}, nil)
		case protocol.MethodTextDocumentReferences:
			var p protocol.ReferenceParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Position.Line != 2 || !p.Context.IncludeDeclaration {
				return reply(ctx, nil, fmt.Errorf("unexpected params %+v (%v)", p, err))
			}
			return reply(ctx, []protocol.Location{
				{URI: uri.File("/tmp/x.go"), Range: protocol.Range{Start: protocol.Position{Line: 2, Character: 5}}},
				{URI: uri.File("/tmp/y.go"), Range: protocol.Range{Start: protocol.Position{Line: 9, Character: 1}}},
			}, nil)
		case protocol.MethodTextDocumentPrepareCallHierarchy:
			var p protocol.CallHierarchyPrepareParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Position.Line != 2 || p.Position.Character != 5 {
				return reply(ctx, nil, fmt.Errorf("unexpected params %+v (%v)", p, err))
			}
			return reply(ctx, []protocol.CallHierarchyItem{{Name: "f", URI: uri.File("/tmp/x.go"), Data: "id"}}, nil)
		case protocol.MethodCallHierarchyIncomingCalls:
			var p protocol.CallHierarchyIncomingCallsParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Item.Name != "f" || p.Item.Data != "id" {
				return reply(ctx, nil, fmt.Errorf("unexpected params %+v (%v)", p, err))
			}
			return reply(ctx, []protocol.CallHierarchyIncomingCall{{
				From:       protocol.CallHierarchyItem{Name: "g", URI: uri.File("/tmp/y.go")},
				FromRanges: []protocol.Range{{Start: protocol.Position{Line: 4, Character: 1}}},
			}}, nil)
		case protocol.MethodTextDocumentFormatting:
			var p protocol.DocumentFormattingParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Options.TabSize != 8 {
				return reply(ctx, nil, fmt.Errorf("unexpected options %+v (%v)", p.Options, err))
			}
			return reply(ctx, []protocol.TextEdit{{
				Range:   protocol.Range{Start: protocol.Position{Line: 2, Character: 8}, End: protocol.Position{Line: 2, Character: 8}},
				NewText: " ",
			}}, nil)
		case protocol.MethodShutdown:
			return reply(ctx, nil, nil)
		case protocol.MethodExit:
			return reply(ctx, nil, nil)
		}
		return reply(ctx, nil, nil)
	}))

	c, err := newClient(ctx, clientConn, nil, "/tmp", Options{})
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}

	select {
	case <-initialized:
	case <-ctx.Done():
		t.Fatalf("server never saw initialized notification: %v", ctx.Err())
	}

	fileURI := uri.File("/tmp/x.go")
	if err := c.DidOpen(ctx, fileURI, "go", "package main\n", 1); err != nil {
		t.Fatalf("DidOpen: %v", err)
	}
	if got := <-opened; got != "package main\n" {
		t.Errorf("server received text %q, want %q", got, "package main\n")
	}

	if err := c.DidChange(ctx, fileURI, 2, TextChange{Text: "package main\n\nfunc f() {}\n"}); err != nil {
		t.Fatalf("DidChange: %v", err)
	}
	raw := <-changed
	var p protocol.DidChangeTextDocumentParams
	_ = json.Unmarshal(raw, &p)
	if p.TextDocument.Version != 2 {
		t.Errorf("server received version %d, want 2", p.TextDocument.Version)
	}
	if len(p.ContentChanges) != 1 || p.ContentChanges[0].Text != "package main\n\nfunc f() {}\n" {
		t.Errorf("server received changes %+v", p.ContentChanges)
	}
	// A full content change must not have a range: with incremental sync, an
	// empty range means inserting the text at the start of the document.
	if strings.Contains(string(raw), `"range"`) {
		t.Errorf("full content change sent with a range: %s", raw)
	}

	items, err := c.Completion(ctx, fileURI, 0, 0)
	if err != nil {
		t.Fatalf("Completion: %v", err)
	}
	if len(items) != 1 || items[0].Label != "Println" {
		t.Fatalf("got items=%v, want one Println", items)
	}

	help, err := c.SignatureHelp(ctx, fileURI, 3, 5)
	if err != nil {
		t.Fatalf("SignatureHelp: %v", err)
	}
	if help == nil || len(help.Signatures) != 1 || help.Signatures[0].Parameters[0].Label != "i int" {
		t.Errorf("got signature help %+v, want Itoa(i int)", help)
	}
	if help, err := c.SignatureHelp(ctx, fileURI, 3, 0); err != nil || help != nil {
		t.Errorf("got signature help %+v (%v) outside of a call, want nil", help, err)
	}

	locs, err := c.Definition(ctx, fileURI, 2, 5)
	if err != nil {
		t.Fatalf("Definition: %v", err)
	}
	if len(locs) != 1 || locs[0].URI != uri.File("/tmp/y.go") || locs[0].Range.Start.Line != 7 {
		t.Errorf("got locations=%+v, want one in /tmp/y.go on line 7", locs)
	}

	refs, err := c.References(ctx, fileURI, 2, 5, true)
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(refs) != 2 || refs[1].URI.Filename() != "/tmp/y.go" || refs[1].Range.Start.Line != 9 {
		t.Errorf("got references=%+v, want two with the second in /tmp/y.go on line 9", refs)
	}

	// The item is passed back to the server as is, with its data.
	fns, err := c.PrepareCallHierarchy(ctx, fileURI, 2, 5)
	if err != nil {
		t.Fatalf("PrepareCallHierarchy: %v", err)
	}
	if len(fns) != 1 || fns[0].Name != "f" {
		t.Fatalf("got call hierarchy items=%+v, want f", fns)
	}
	calls, err := c.IncomingCalls(ctx, fns[0])
	if err != nil {
		t.Fatalf("IncomingCalls: %v", err)
	}
	if len(calls) != 1 || calls[0].From.Name != "g" || len(calls[0].FromRanges) != 1 || calls[0].FromRanges[0].Start.Line != 4 {
		t.Errorf("got incoming calls=%+v, want one from g on line 4", calls)
	}

	edits, err := c.Formatting(ctx, fileURI, protocol.FormattingOptions{TabSize: 8})
	if err != nil {
		t.Fatalf("Formatting: %v", err)
	}
	if len(edits) != 1 || edits[0].NewText != " " || edits[0].Range.Start.Line != 2 {
		t.Errorf("got edits=%+v, want one space inserted on line 2", edits)
	}

	if err := c.Shutdown(ctx); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}

// jsonrpc2DecodeParams unmarshals a request's params into v.
func jsonrpc2DecodeParams(req jsonrpc2.Request, v any) error {
	return json.Unmarshal(req.Params(), v)
}

// pipeConns wires two jsonrpc2.Conns together via in-memory pipes.
func pipeConns(t *testing.T) (clientConn, serverConn jsonrpc2.Conn) {
	t.Helper()
	cToSRead, cToSWrite := io.Pipe()
	sToCRead, sToCWrite := io.Pipe()
	clientConn = jsonrpc2.NewConn(jsonrpc2.NewStream(fakenet.NewConn("client", sToCRead, cToSWrite)))
	serverConn = jsonrpc2.NewConn(jsonrpc2.NewStream(fakenet.NewConn("server", cToSRead, sToCWrite)))
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
	})
	return
}

// TestClient_LogsServerErrors checks that errors the server reports on its own
// (like a failed workspace load) reach the log instead of being dropped.
func TestClient_LogsServerErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, serverConn := pipeConns(t)
	serverConn.Go(ctx, jsonrpc2.ReplyHandler(func(ctx context.Context, reply jsonrpc2.Replier, req jsonrpc2.Request) error {
		if req.Method() == protocol.MethodInitialize {
			return reply(ctx, &protocol.InitializeResult{}, nil)
		}
		return reply(ctx, nil, nil)
	}))

	logged := make(chan string, 10)
	logf := func(format string, args ...any) { logged <- fmt.Sprintf(format, args...) }
	if _, err := newClient(ctx, clientConn, nil, "/tmp", Options{Logf: logf}); err != nil {
		t.Fatal(err)
	}

	_ = serverConn.Notify(ctx, protocol.MethodWindowLogMessage, &protocol.LogMessageParams{Type: protocol.MessageTypeInfo, Message: "all good"})
	_ = serverConn.Notify(ctx, protocol.MethodWindowShowMessage, &protocol.ShowMessageParams{Type: protocol.MessageTypeError, Message: "load failed\n"})
	select {
	case got := <-logged:
		if got != "server error: load failed" {
			t.Errorf("logged %q", got)
		}
	case <-ctx.Done():
		t.Fatal("server error not logged")
	}
}

// TestClient_Diagnostics checks that the diagnostics the server publishes
// reach the callback.
func TestClient_Diagnostics(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, serverConn := pipeConns(t)
	serverConn.Go(ctx, jsonrpc2.ReplyHandler(func(ctx context.Context, reply jsonrpc2.Replier, req jsonrpc2.Request) error {
		if req.Method() == protocol.MethodInitialize {
			var p protocol.InitializeParams
			if err := jsonrpc2DecodeParams(req, &p); err != nil || p.Capabilities.TextDocument.PublishDiagnostics == nil {
				return reply(ctx, nil, fmt.Errorf("no diagnostics capability in %+v (%v)", p.Capabilities, err))
			}
			return reply(ctx, &protocol.InitializeResult{}, nil)
		}
		return reply(ctx, nil, nil)
	}))

	published := make(chan protocol.PublishDiagnosticsParams, 1)
	opts := Options{Diagnostics: func(p protocol.PublishDiagnosticsParams) { published <- p }}
	if _, err := newClient(ctx, clientConn, nil, "/tmp", opts); err != nil {
		t.Fatal(err)
	}

	_ = serverConn.Notify(ctx, protocol.MethodTextDocumentPublishDiagnostics, &protocol.PublishDiagnosticsParams{
		URI:     uri.File("/tmp/x.go"),
		Version: 3,
		Diagnostics: []protocol.Diagnostic{{
			Range:    protocol.Range{Start: protocol.Position{Line: 4, Character: 1}},
			Severity: protocol.DiagnosticSeverityError,
			Message:  "undefined: x",
		}},
	})
	select {
	case got := <-published:
		if got.URI != uri.File("/tmp/x.go") || got.Version != 3 || len(got.Diagnostics) != 1 ||
			got.Diagnostics[0].Message != "undefined: x" || got.Diagnostics[0].Range.Start.Line != 4 {
			t.Errorf("published %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("diagnostics not published")
	}
}

func TestDecodeLocations(t *testing.T) {
	loc := `{"uri":"file:///tmp/x.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":3}}}`
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{raw: "null", want: 0},
		{raw: "[]", want: 0},
		{raw: loc, want: 1},
		{raw: "[" + loc + "," + loc + "]", want: 2},
	} {
		locs, err := decodeLocations(json.RawMessage(tc.raw))
		if err != nil {
			t.Errorf("decodeLocations(%s): %s", tc.raw, err)
			continue
		}
		if len(locs) != tc.want {
			t.Errorf("decodeLocations(%s) = %+v, want %d locations", tc.raw, locs, tc.want)
		}
		for _, l := range locs {
			if l.URI != "file:///tmp/x.go" || l.Range.Start.Character != 2 {
				t.Errorf("decodeLocations(%s): bad location %+v", tc.raw, l)
			}
		}
	}
}

// TestStartWith_ServerExits checks that a server that exits before replying
// to initialize, like gopls panicking on its arguments, fails the start with
// its stderr logged instead of leaving it waiting for the reply forever.
func TestStartWith_ServerExits(t *testing.T) {
	if os.Getenv("LSP_TEST_EXITING_SERVER") != "" {
		// The server: read the start of initialize, then die.
		_, _ = io.ReadAtLeast(os.Stdin, make([]byte, 16), 16)
		fmt.Fprintln(os.Stderr, "panic: boom")
		os.Exit(2)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu     sync.Mutex
		logged []string
	)
	logf := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		logged = append(logged, fmt.Sprintf(format, args...))
	}
	_, err = StartWith(ctx, t.TempDir(), Options{
		Command: exe,
		Args:    []string{"-test.run=^TestStartWith_ServerExits$"},
		Env:     append(os.Environ(), "LSP_TEST_EXITING_SERVER=1"),
		Logf:    logf,
	})
	if err == nil {
		t.Fatal("started")
	}
	if ctx.Err() != nil {
		t.Fatalf("waited for the server that is gone: %s", err)
	}
	if !strings.Contains(err.Error(), "exited: exit status 2") {
		t.Errorf("error %q doesn't tell the server exited", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := filepath.Base(exe) + " stderr: panic: boom"; !slices.Contains(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}

func TestLineLogger(t *testing.T) {
	var logged []string
	l := &lineLogger{logf: func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }, prefix: "p: "}
	for _, s := range []string{"one\r\ntw", "o\n\nthr", "ee"} {
		_, _ = l.Write([]byte(s))
	}
	l.flush()
	if want := []string{"p: one", "p: two", "p: three"}; !slices.Equal(logged, want) {
		t.Errorf("logged %q, want %q", logged, want)
	}
}
