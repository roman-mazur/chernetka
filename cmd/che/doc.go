// Command che starts an interactive text editor in your terminal.
//
// Usage:
//
//	che [-root dir] [-at line:col] [file]
//	some-command | che
//	che -exeproxy purpose
//
// When no file is given and stdin is a pipe, edit opens the piped content in a
// read-only buffer. When no file and no pipe are present, a blank scratch
// buffer is opened instead. A file that does not exist is created when it's saved.
//
// Opening a directory is also supported. Editor will display a terminal UI allowing
// to navigate the directory tree. Pressing Enter on a file will attempt opening this
// file in the right pane of your terminal, and so will picking a file with Quick open.
// The main editor opened this way searches files (see Quick open) in the same directory.
//
// The -root flag sets the project directory to search files in. It defaults to the
// opened directory or the working one. The -at flag moves the cursor to the 1-based line
// and byte column (optional) of the opened file.
//
// With -exeproxy purpose, che does not edit: it runs the commands the editors of the terminal tab
// send for the purpose in the terminal pane it is started in: the Go tests and programs of the line
// actions (the purpose "go-run"), and the git diff shown with Ctrl+D (the purpose "git-diff").
// The editor starts it itself when needed.
//
// Each terminal tab has its own main editor, command proxies, and che-img: the directory browser
// opens files in the main editor of its tab. The panes che creates remember their tab in the
// CHE_TAB environment variable.
//
// # Terminals
//
// che creates the panes for the main editor (on the right), the command proxies and che-img
// with the first supported multiplexer or terminal it runs in:
//
//	tmux              split-window (3.2 or newer); the tab is the tmux window; the pane is
//	                  closed when its process exits
//	kitty             kitty @ launch with the splits layout; the tab is the kitty tab;
//	                  the remote control must listen on a socket (allow_remote_control
//	                  and listen_on in kitty.conf)
//	WezTerm           wezterm cli split-pane; the tab is the WezTerm tab
//	Windows Terminal  wt split-pane; the tab is the pane che started in (Windows Terminal
//	                  cannot be asked about its tabs), so it's shared with the panes che creates
//	Ghostty (macOS)   AppleScript; the tab is the one selected when che starts
//
// The programs in the new panes get the PATH of che, so they find the same tools.
// In other terminals, all the tabs share one main editor and one che-img, the directory browser
// opens the files itself, and che-img and the command proxies are to be started in other
// panes by hand (che-img, che -exeproxy go-run for the Go line actions, and
// che -exeproxy git-diff for Ctrl+D).
//
// # Images and diagrams
//
// PNG images and d2 diagrams are shown with che-img (see its docs in cmd/che-img).
// If che-img is not running, che launches it in a new terminal pane below.
// A .d2 file is also opened for editing. When che is started with an image and has
// nothing else open, it turns into che-img in the same pane.
//
// # Review mode
//
// The editor starts in review mode. The cursor moves up to the end of the line,
// right after its last character. Shift with the arrows (or Home/End) selects the text,
// and Shift+click selects it from the cursor to the clicked position.
//
//	h / ←    move left
//	l / →    move right
//	j / ↓    move down
//	k / ↑    move up
//	0        jump to the first non-blank character of the line, or to its start
//	         if the cursor is already there or within the indentation (same for Home)
//	$        jump to end of line (same for End)
//	Ctrl+A / Ctrl+E
//	         same as Home / End (in any mode)
//	g / G    jump to the first / last line
//	Space    scroll one screen down
//	b        scroll one screen up
//	i        enter insert mode before the cursor
//	a        enter insert mode after the cursor
//	A        enter insert mode at end of line
//	o        open a new line below and enter insert mode
//	x        delete the character under the cursor, or the selected text
//	Delete   the same as x
//	y        copy the selected text to the clipboard
//	v        expand the selection to the enclosing code structure (see below)
//	V        shrink the selection back to what v or Ctrl+W expanded last
//	Ctrl+W   expand the selection like v (in any mode)
//	+ / =    increase tab width
//	-        decrease tab width
//	:        enter command mode
//	/        search (see below)
//	n / N    move to the next / previous search match
//	d        go to the definition of the symbol under the cursor (see Code suggestions)
//	r        list the references of the symbol under the cursor in the tool buffer
//	c        list the callers of the function under the cursor in the tool buffer
//	e        list the problems of the open files in the tool buffer
//	Esc      clear the selection and the search highlights
//	Ctrl+O   quick open a file or switch to a buffer (in any mode)
//	Ctrl+N   create a new file (in any mode, see New files)
//	Ctrl+F   search (in any mode)
//	Ctrl+G   search the project files (in any mode, see Project search)
//	Ctrl+L   open the command line to go to a line with :N (in any mode)
//	Ctrl+D   save the current file and show its git diff in a terminal pane on the right (in any mode);
//	         the pane is opened once and reused for the next diff, like the pane of the Go line actions
//	Ctrl+S   save the current buffer (in any mode)
//	Ctrl+C   copy the selected text to the clipboard (in any mode); also Ctrl+Insert
//	Ctrl+X   cut the selected text to the clipboard (in any mode); also Shift+Delete
//	Ctrl+V   paste the clipboard text, replacing the selection (in any mode); also Shift+Insert
//	Ctrl+Z   undo the last change (in any mode)
//	Ctrl+Shift+Z
//	         redo the undone change (in any mode, in a terminal supporting the kitty keyboard
//	         protocol, like Ghostty, kitty, or WezTerm; it's undo in other terminals)
//	Enter    engage the line action if the line is marked with ▶, move down otherwise
//	Ctrl+R   re-run the last engaged line action
//	Ctrl+Alt+← / Ctrl+Alt+→
//	         go back / forward in the navigation history (in any mode)
//	q        close the buffer if it has no unsaved changes; che exits when the last one is closed
//	Ctrl+Q   exit che, closing all the buffers, if the current one has no unsaved changes (in any mode)
//
// # Line actions
//
// Some lines can be engaged with Enter, they are marked with a green ▶ on the right.
// The unsaved changes of the file are saved before the action runs (also with Ctrl+R).
//
// d2 diagrams: the first line of a .d2 file and the line opening a ```d2 code block in
// a Markdown file show the diagram with che-img. After editing the diagram, press Ctrl+R
// to show it again.
//
// Markdown task list items: Enter on a line like "- [ ] task" checks the item, and
// unchecks it on "- [x] task". Ctrl+R does not toggle it again.
//
// Go tests and programs: Enter on the line declaring a test like "func TestName(t *testing.T)"
// runs it with go test, a benchmark like "func BenchmarkName(b *testing.B)" is run with
// go test -bench, and Enter on "func main()" of a main package runs the program
// with go run. The command runs in the directory of the file in a terminal pane below: the pane
// is opened once, and the next command interrupts the one still running there (like Ctrl+C,
// it's killed if it does not exit in 2s) and reuses the pane, clearing it.
// Ctrl+R runs it again, also after editing another file.
//
// # Insert mode
//
//	Esc        clear the selection, or return to review mode without one
//	(any)      insert the printable character at the cursor, replacing the selection;
//	           an opening bracket or quote is closed, and typing the closing one
//	           in the empty pair moves over it
//	Tab        insert a tab character; with a selection, indent the selected lines
//	Shift+Tab  unindent the selected lines, or the cursor line without a selection
//	Backspace  delete the character before the cursor;
//	           if at column 0, join the line with the one above
//	Delete     delete the character after the cursor;
//	           if at the line end, join the line with the one below
//	Enter      split the line at the cursor, keeping its indentation on the new line
//	           (taken from the line above if the line is empty; one level deeper after
//	           an opening bracket, a closing bracket right after the cursor goes below)
//	← → ↑ ↓   move the cursor without leaving insert mode
//	Ctrl+R     re-run the last engaged line action
//	Ctrl+/     comment out the line or the selected lines, or uncomment them
//	Ctrl+W     expand the selection to the enclosing code structure; typing replaces it
//
// # Structure selection
//
// v and Ctrl+W select the word at the cursor, then each press selects the
// enclosing element: the syntax nodes in the languages highlighted with a
// tree-sitter grammar (all but Markdown, Dockerfiles, and git files), for example an
// identifier, the call it's in, the statement, the block, and the function.
// In other files, the elements are the word, the contents of the enclosing
// brackets or quotes, the same with the brackets, the line, the paragraph
// (separated by blank lines), and the whole document. The cursor moves to the
// end of the selection, which can be copied, cut, deleted, or typed over.
// V shrinks it back step by step until another change of the selection or
// the cursor.
//
// # Code suggestions
//
// Suggestions come from a language server: gopls for Go files, and the one
// built into the cue command for CUE files. They are shown while typing a word,
// after a selector dot, and where an argument of a call starts: the variables
// named as the parameters of the call are suggested as its arguments. Where the
// server has nothing to suggest, like in comments and strings, the most
// frequent word of the file extending the typed one is.
//
//	Tab        accept the suggestion (adding a missing import if needed)
//	↑ ↓        cycle through the alternatives, if there are several
//	Esc        dismiss the suggestion (press again to return to review mode)
//
// Go and CUE files are formatted with their language server when saved.
//
// The problems the language server finds are shown as diagnostics: the line
// numbers of the lines with errors are red, and yellow with warnings. The
// problem of the cursor line is explained at the end of the line, and the
// status bar counts the errors (E) and warnings (W) of the file. In review
// mode, e lists the problems in the tool buffer, like "error: undefined: x":
// the ones of the current file first, then the ones of the other open files
// (an empty "no problems" list if there are none).
//
// Ctrl+click on a symbol, or d in review mode, goes to its definition, opening
// its file if needed. Ctrl+O and Enter switch back to the previous buffer, and
// Ctrl+Alt+← returns to where the cursor was.
//
// In review mode, r lists the references of the symbol under the cursor in the
// tool buffer, including its declaration, with the lines they are on: the ones
// in the current file first, then by file. c lists the calls of the function
// under the cursor, with the name of the calling function before each line. If
// the language server is still starting, the list is shown once it's ready.
// If nothing is found, an empty list titled like "no references of Name" is
// shown, and the keys stay in the file.
//
// Click the path of the file in the status bar to copy it (relative to the project
// directory): the terminal cannot select text while the editor handles the mouse.
//
// Unsaved changes of a file are saved automatically when switching to another
// buffer or when the terminal loses focus (if the terminal supports focus reporting).
// When an open file is changed outside the editor, its buffer is reloaded,
// discarding the unsaved changes.
//
// # Tool buffer
//
// Lists of results, like the project search matches or the references of a symbol,
// are shown in the tool buffer at the bottom, below the status bar. The list takes the
// keyboard focus when it's shown, and its title row counts the items.
//
//	↑ ↓ / j k  select an item (also a click)
//	Enter      go to the location of the item, focusing the file (also a double click)
//	Esc / q    close the list
//	Ctrl+J     switch the focus between the list and the file; show the closed list again
//	Alt+↓      go to the next item of the list, keeping the focus where it is (in any mode)
//	Alt+↑      go to the previous item of the list
//
// # Git changes
//
// The line numbers of a file committed to git show how the buffer differs from
// its version in HEAD, including the unsaved changes: green for the inserted lines,
// blue for the modified ones, and light grey when only the white space changed.
// The line number right above the deleted lines is underlined in red (the first
// line when the lines at the start are deleted). The colors of the problems found
// by the language server take priority, the underline is kept with them. The cursor
// line number keeps the color of its change and is shown in bold.
//
// Files that are not committed, like the new ones, are not marked. Commits and
// checkouts made outside the editor are noticed within a couple of seconds.
//
// # Search and replace
//
// Type a regular expression (Go syntax) after / to search. The cursor moves to the
// first match from its position as you type, and all the matches are highlighted.
//
//	Tab / ↓ / Ctrl+F  move to the next match
//	Shift+Tab / ↑     move to the previous match
//	Enter             keep the cursor at the match and the matches highlighted
//	Esc               cancel, returning the cursor and the previous search highlights
//
// Like in sed, /pattern/replacement replaces the matches when Enter is pressed:
// all of them in the buffer, like with the g flag. In the replacement, & is the
// whole match, \1..\9 are the groups, \n and \t are a new line and a tab, and
// \/ is a slash (in the pattern too).
//
// # Project search
//
// Ctrl+G opens the command line to type a regular expression (Go syntax) to search for
// in the project directory. The case is ignored unless the pattern has an upper-case
// letter (an escape like \S does not count), the command line says "ignoring case" then.
// ↑ recalls the last searched pattern.
//
// Enter starts the search in the background, and the matches are shown in the tool buffer
// as they are found, one item per matching line going to the first match on it. The title
// counts the matches and the files with them. The search stops after the first 1000 matches;
// a new search cancels the running one. Like with quick open, the files ignored by git are
// not searched, nor are binary files and files larger than 4 MB. The unsaved changes of
// the open files are searched instead of the files' content.
//
// In the directory browser, Ctrl+G searches the browsed directory, and going to a match
// opens its file in the main editor of the terminal tab at the match, starting the main
// editor if needed. The list keeps the keyboard focus then: the main editor is in another
// pane, and Enter on the next item shows it there too. The main editor saves its changes
// when it loses the focus, so its unsaved changes are searched as well.
//
// # Command mode
//
// Entered by pressing : in review mode. Type a command and press Enter to run it.
// Backspace removes the last character; on an empty command line, it closes it.
// The command line, the search and the file picker opened from insert mode return
// to insert mode when they are closed.
//
//	:q       close the buffer, discarding its unsaved changes
//	:w       save the current buffer
//	:w path  save the current buffer to path
//	:wq      save and close the buffer
//	:pbcopy  copy the selected text to the clipboard (also :pbcut and :pbpaste)
//	:e query quick open a file (see below)
//	:n path  create a new file (see below)
//	:grep p  search the project files for the pattern p (see Project search)
//	:N       go to line N
//	Esc      cancel
//
// # Quick open
//
// Ctrl+O types :e in the command line. The matches for the query that follows are
// shown in the status bar: the open buffers first, starting from the previously
// used one, then the files in the project directory. The query characters must appear
// in the path in the same order, not necessarily next to each other. Files ignored
// by git are not listed.
//
//	Tab / ↓ / Ctrl+O   select the next match
//	Shift+Tab / ↑      select the previous match
//	Enter              open the selected match; without matches, open the query
//	                   as a path in the project directory (a new file if it does not exist)
//	Esc                cancel
//
// Ctrl+O and Enter switch to the previous buffer.
//
// # New files
//
// Ctrl+N types :n in the command line, followed by the directory of the current file.
// The path is relative to the project directory, and an absolute path can be typed too.
// Enter starts a new buffer, or opens the file if it exists: the command line marks such
// a path with (exists), and a directory with (dir). The new buffer is in insert mode.
// The file is written when the buffer is saved, together with its missing parent directories.
//
// In the directory tree, the path starts with the selected directory: the one under the cursor,
// or the one holding the file under the cursor. The buffer is started in the main editor,
// like the opened files.
package main
