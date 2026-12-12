- [x] Text selection: with kb and mouse
- [x] Experiment with markdown syntax highlight
- [x] Extend Go syntax highlight
- [x] Commit description syntax highlight
- [x] Rebase file highlight
- [x] Text selection: copy / paste / cut
- [x] Fix mouse click offset issue (with tabs and utf-8)
- [x] Horizontal scroll
- [x] Address race issues in the Editor/Run test
- [x] Navigate to line number
- [x] Action on md checkboxes
- [x] Run tests from review mode (action on a test function definition)
- [x] Same for main function
- [x] ctrl+/ for comments
- [x] LSP diagnostics (line marker + status bar with problems count)
- [x] Unify how text content is distinguished by the buffer
- [x] Navigation history: go to definition, go back
- [x] Undo/redo
- [x] Mouse selection not working (mouse click with Shift)
- [x] Grapheme clusters handling (one symbol with multiple code points)
- [x] Unify how external commands are run (consider a helper process that receives commands to execute): d2, go run, git diff
- [x] Create new file (with parent dirs)

- consider removing AfterEdit from the extension interface
- project search (render with the tool buffer)
- project search inter-process (dir + main editor)
- find references (render with the tool buffer), call hierarchy, diagnostics using the tool buffer
- git diff coloring the line number (greenish for insert, blueish for change, greying for whitespace change, red underline for deletion)
- present a choice on what version to keep when content is updated outside the editor
- store and visualize local history based on change.History (to define where to persist)
- quick open on large repos (Chromium, AOSP): lift the 20k files cap, cache the list, match faster off the UI loop

- [x] Windows support for spawning the main editor in a new pane, and Linux support outside tmux
- Allow selecting the path in the status bar to copy
- code structure selection
- key bindings / commands registry
- simplify prompts logic (too much state tracking and switching prompts)

- fix the jump after the focus in: scroll in the background, click a line, the view jumps so the old cursor line is at the top
  (render resets `noKeyboard` after each frame, so the next frame without input scrolls to the cursor;
  also, the off-screen cursor is drawn clamped to the edge);
  keep it simple, `noKeyboard` must not need clearing in every non-key path (bracketed paste)

- [x] Right col after return (understand tabs)

- multiple cursors
- SQL syntax highlight
- LLM-based code suggestions
