package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"rmazur.io/chernetka/internal/cheimg"
	"rmazur.io/chernetka/internal/content"
	"rmazur.io/chernetka/internal/debugflags"
	"rmazur.io/chernetka/internal/editor"
	"rmazur.io/chernetka/internal/editor/extcomment"
	"rmazur.io/chernetka/internal/editor/extd2"
	"rmazur.io/chernetka/internal/editor/extgit"
	"rmazur.io/chernetka/internal/editor/extgo"
	"rmazur.io/chernetka/internal/editor/extindent"
	"rmazur.io/chernetka/internal/editor/extlsp"
	"rmazur.io/chernetka/internal/editor/extmd"
	"rmazur.io/chernetka/internal/editor/extsyntaxhl"
	"rmazur.io/chernetka/internal/editor/navigation"
	"rmazur.io/chernetka/internal/logger"
	"rmazur.io/chernetka/internal/remotectl"
	"rmazur.io/chernetka/internal/vt"
	"rmazur.io/chernetka/internal/vt/tabscope"
)

func main() {
	rootFlag := flag.String("root", "", "project `dir` to search files in (defaults to the opened directory or the working one)")
	proxyFlag := flag.String("exeproxy", "", "run the commands sent by the editor for the `purpose` instead of editing")
	atFlag := flag.String("at", "", "`line:col` to move the cursor to in the opened file, both 1-based")
	flag.Parse()
	if *proxyFlag != "" {
		runCommandProxy(*proxyFlag)
		return
	}

	term, err := vt.SystemTerminal()
	if err != nil {
		log.Fatal("no terminal detected:", err)
	}
	defer term.Close()

	go tabscope.ID() // Resolve the terminal tab early: talking to the terminal is slow.
	var (
		edit    editor.Editor
		skipCtl bool
	)

	logf, _ := logger.UserLogFile()
	edit.LogEmbed = logger.Embed(logf)
	edit.LogDebug = debugflags.IsEnabled("logdebug")
	viewer := newImageViewer(logf)
	delegate := editDelegate{
		edit:   &edit,
		logf:   logf,
		viewer: viewer,
		differ: newPaneRunner(gitDiffPurpose, "right", logf),
		replaceWithViewer: func(path string) error {
			return replaceWithImageViewer(path, func() { _ = term.Close() })
		},
	}

	edit.OpenPath = delegate.openFile
	edit.ShowDiff = delegate.showDiff
	debugEnv(logf)

	edit.Extend(new(extindent.Integration)) // Before LSP to handle tab on selection first.
	edit.Extend(new(extlsp.Integration))
	edit.Extend(new(extsyntaxhl.Integration))
	edit.Extend(&extd2.Integration{Viewer: viewer})
	edit.Extend(new(extmd.Integration))
	edit.Extend(new(extcomment.Integration))
	edit.Extend(&extgo.Integration{Runner: newPaneRunner(goRunPurpose, "down", logf)})
	edit.Extend(new(extgit.Integration))

	if flag.NArg() < 1 {
		stat, err := os.Stdin.Stat()
		if err != nil {
			panic(err)
		}
		if pipeUsed := stat.Mode()&os.ModeCharDevice == 0; pipeUsed {
			_ = edit.OpenReader("", os.Stdin)
		} else {
			edit.New()
		}
	} else {
		path := flag.Arg(0)

		info, err := os.Stat(path)
		switch {
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			_ = term.Close() // log.Fatal skips deferred calls.
			log.Fatal("cannot get path info:", err)
		case err == nil && info.IsDir():
			delegate.root = path
			edit.OpenDir(path, &delegate)
			edit.OpenPath = delegate.OpenFile // The directory tree stays, like after Enter on a file.
			// The project search results are shown in the main editor like the files.
			edit.GoToPath = delegate.goTo
			skipCtl = true
		default:
			delegate.openFile(path)
			if *atFlag != "" {
				pos, err := parseLineCol(*atFlag)
				if err != nil {
					_ = term.Close()
					log.Fatal("bad -at flag: ", err)
				}
				(&editor.GoTo{Location: navigation.Location{Path: path, Position: pos}}).DoOnEditor(&edit)
			}
		}
	}
	if *rootFlag != "" {
		delegate.root = *rootFlag
	}
	if abs, err := filepath.Abs(delegate.root); err == nil {
		delegate.root = abs
	}
	edit.Root = delegate.root

	if !skipCtl {
		defer startCtlServer(&delegate, logf)()
	}

	edit.Run(term)
}

// startCtlServer receives the files to open from the other che processes in the same terminal tab.
// Resolving the tab may take a while, so the server starts in the background.
// The returned function stops the server.
func startCtlServer(e remotectl.Executor, logf logger.Func) (stop func()) {
	var (
		mu      sync.Mutex
		srv     *remotectl.Server
		stopped bool
	)
	go func() {
		s, err := remotectl.NewServer(remotectl.EditorEndpoint.InTab())
		if err != nil {
			logf("ctl error: %s", err)
			return
		}
		mu.Lock()
		if stopped {
			mu.Unlock()
			_ = s.Close()
			return
		}
		srv = s
		mu.Unlock()
		s.Run(e, logf)
	}()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		if srv != nil {
			_ = srv.Close()
		}
	}
}

const doDebugEnv = false

func debugEnv(logf logger.Func) {
	if !doDebugEnv {
		return
	}
	env := os.Environ()
	envKeys := make([]string, len(env))
	for i := range env {
		envKeys[i], _, _ = strings.Cut(env[i], "=")
	}
	logf("env: %v", envKeys)
	for _, key := range []string{"GHOSTTY_SHELL_FEATURES", "TERM_PROGRAM"} {
		logf("%s = %q", key, os.Getenv(key))
	}
}

type editDelegate struct {
	edit   *editor.Editor
	logf   logger.Func
	viewer extd2.Viewer
	differ remotectl.Executor // runs the git diff commands
	root   string             // the project directory, paths passed to OpenFile are relative to it

	// sendCommand sends the command to the main editor of the terminal tab.
	// The remotectl.EditorEndpoint of the tab is used if it's nil.
	sendCommand func(cmd *remotectl.CommandData) error
	// startMainEditor starts the main editor with the arguments of che in a new pane.
	// openMainEditor is used if it's nil.
	startMainEditor func(args []string) error

	// replaceWithViewer turns che into che-img showing the image at path.
	// It returns only if che-img cannot be found.
	replaceWithViewer func(path string) error
}

// openFile opens the file at path in the editor. Images are shown with che-img instead,
// and diagrams are shown with che-img in addition to being opened for editing.
// If nothing is open in the editor yet, che turns into che-img to show an image.
// A file that does not exist has nothing to show, so it's always opened for editing.
// It must be called on the editor goroutine or before the editor runs.
func (ed *editDelegate) openFile(path string) {
	imgKind := cheimg.KindOf(path)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		imgKind = cheimg.KindUnsupported
	}
	if imgKind == cheimg.KindImage && ed.edit.Top() == nil {
		ed.logf("replacing the editor with che-img for %s", path)
		err := fmt.Errorf("cannot start che-img: %w", ed.replaceWithViewer(path))
		ed.logf("%s", err)
		ed.edit.OpenBuffer(&editor.Buffer{Path: path, Content: &content.ErrorContent{Error: err}})
		return
	}

	if imgKind != cheimg.KindUnsupported {
		if abs, err := filepath.Abs(path); err == nil {
			// The viewer runs in another process that may have a different working directory.
			path = abs
		}
		ed.viewer.Show(cheimg.Item{Path: path})
	}
	if imgKind != cheimg.KindImage {
		(&editor.OpenFile{Path: path}).DoOnEditor(ed.edit)
	}
}

// showDiff shows the git changes of the file at path in the diff pane on the right.
func (ed *editDelegate) showDiff(path string) {
	ed.differ.ExecuteCommand(gitDiffCommand(path))
}

// gitDiffCommand returns the command showing the changes of the file at path
// since the last commit, both staged and not. It runs without a pager: the pane is reused
// for the next diff, and a pager would wait for its input.
func gitDiffCommand(path string) remotectl.CommandData {
	return remotectl.CommandData{
		Action:  "exe",
		WorkDir: filepath.Dir(path),
		Args:    []string{"git", "--no-pager", "diff", "HEAD", "--", path},
	}
}

// shellQuote quotes s as a single word for a POSIX shell: nothing is expanded inside
// the single quotes, and a single quote is closed, escaped, and reopened.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ExecuteCommand runs the commands the other che processes of the terminal tab send to the
// main editor. The "open" command opens the file at the path in its first argument,
// moving the cursor to the 1-based line and column of the optional next two arguments.
func (ed *editDelegate) ExecuteCommand(cmd remotectl.CommandData) {
	var editorCommand editor.Command

	switch cmd.Action {
	case "open":
		path, pos, err := parseOpenArgs(cmd.Args)
		if err != nil {
			ed.logf("bad remote cmd %v: %s", cmd, err)
			return
		}
		if pos != nil {
			editorCommand = &editor.GoTo{Location: navigation.Location{Path: path, Position: *pos}}
		} else {
			editorCommand = editor.CommandFunc(func(*editor.Editor) { ed.openFile(path) })
		}
	default:
		ed.logf("ignore remote cmd: %s", cmd.Action)
		return
	}

	ed.logf("remote cmd: %s", cmd.Action)
	ed.edit.Send(editorCommand)
}

// OpenFile opens the file from the project directory in the main editor of the terminal tab,
// starting one if necessary. The file is opened in this editor if that fails.
func (ed *editDelegate) OpenFile(path string) {
	path = ed.absPath(path)
	if !ed.openInMainEditor(path, nil) {
		ed.openFile(path)
	}
}

// goTo shows the location in the main editor of the terminal tab like OpenFile,
// reporting false if it fails: the location is shown in this editor then.
func (ed *editDelegate) goTo(loc editor.Location) bool {
	return ed.openInMainEditor(ed.absPath(loc.Path), &loc.Position)
}

// absPath resolves the path in the project directory: the main editor may run in another one.
func (ed *editDelegate) absPath(path string) string {
	if !filepath.IsAbs(path) {
		path = filepath.Join(ed.root, path)
	}
	return path
}

// openInMainEditor sends the command to open the file at the absolute path to the main editor,
// starting the main editor if it's not running. It moves the cursor to pos if it's set.
func (ed *editDelegate) openInMainEditor(path string, pos *content.Position) bool {
	send, start := ed.sendCommand, ed.startMainEditor
	if send == nil {
		send = func(cmd *remotectl.CommandData) error {
			s, err := remotectl.Client(remotectl.EditorEndpoint.InTab())
			if err != nil {
				return err
			}
			defer s.Close()
			return s.Send(cmd)
		}
	}
	if start == nil {
		start = openMainEditor
	}

	err := send(&remotectl.CommandData{Action: "open", Args: openArgs(path, pos)})
	if err == nil {
		return true
	}
	if !errors.Is(err, os.ErrNotExist) {
		ed.logf("cannot send a command: %s", err)
		return false
	}
	ed.logf("starting main editor")
	if err := start(mainEditorArgs(ed.root, path, pos)); err != nil {
		ed.logf("error with main editor: %s", err)
		return false
	}
	return true
}

// openArgs returns the arguments of the "open" command: the path,
// and the 1-based line and column of pos if it's set.
func openArgs(path string, pos *content.Position) []string {
	if pos == nil {
		return []string{path}
	}
	return []string{path, strconv.Itoa(pos.Line + 1), strconv.Itoa(pos.Col + 1)}
}

// parseOpenArgs parses the arguments of the "open" command, see openArgs.
func parseOpenArgs(args []string) (path string, pos *content.Position, err error) {
	switch len(args) {
	case 1:
		return args[0], nil, nil
	case 3:
		p, err := parsePosition(args[1], args[2])
		return args[0], &p, err
	default:
		return "", nil, fmt.Errorf("want the path, and optionally the line and column, got %d arguments", len(args))
	}
}

// parseLineCol parses the "line:col" position of the -at flag, the column is optional.
func parseLineCol(s string) (content.Position, error) {
	line, col, found := strings.Cut(s, ":")
	if !found {
		col = "1"
	}
	return parsePosition(line, col)
}

// parsePosition converts the 1-based line and column (in bytes) to a position.
func parsePosition(line, col string) (content.Position, error) {
	l, err := strconv.Atoi(line)
	if err != nil || l < 1 {
		return content.Position{}, fmt.Errorf("bad line %q", line)
	}
	c, err := strconv.Atoi(col)
	if err != nil || c < 1 {
		return content.Position{}, fmt.Errorf("bad column %q", col)
	}
	return content.Position{Line: l - 1, Col: c - 1}, nil
}

// mainEditorArgs returns the arguments of che starting the main editor with root as its
// project directory, and opening the file at path at pos if it's set.
func mainEditorArgs(root, path string, pos *content.Position) []string {
	argv := []string{"-root", root}
	if pos != nil {
		argv = append(argv, "-at", fmt.Sprintf("%d:%d", pos.Line+1, pos.Col+1))
	}
	return append(argv, path)
}
