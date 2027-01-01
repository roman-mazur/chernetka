# tree-sitter parsing hangs

The closed fuzzing PR #2, which fuzzed che as a subprocess, found che hanging in
`ts_parser_parse_with_options`, called from `tsHighlighter.reparse`, with its seed inputs 0
(`new.cue`) and 2 (`new.go`), on every run. The inputs and the run log were kept on the branch
of the PR only, which is deleted: there is no input to replay.

The binding has changed since: tree-sitter v0.27.2 is bound directly (`gotreesitter`), and
`Parser.Parse` calls `ts_parser_parse_string` with no time limit, so a hang in the parser would
still block the editor.

`FuzzEditor` loads the syntax highlighting, so it can hit it. A hang there is caught by
`failOnHang`, which panics on its own goroutine after 10s: the fuzzing discards the output of
the worker process, so the fuzz log shows only `fuzzing process hung or terminated unexpectedly:
exit status 2`. The fuzz run of PR #39 failed so on a `.sh` input that passes when re-run, so
it may have been a stalled machine instead. The fuzz workflow re-runs a failing input with go
test, which shows the goroutines of a hang.

Possible fix: parse with a progress callback that cancels the parse after a time limit, and
keep the old tree then.
