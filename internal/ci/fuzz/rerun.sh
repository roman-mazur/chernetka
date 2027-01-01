#!/usr/bin/env bash
# Re-runs the failing inputs saved to $CORPUS with go test into rerun.log, and outputs
# reproduced=true if one of them fails again. Unlike the fuzzing, which discards the output
# of a crashed worker process, go test keeps the stack traces.

set +e
reproduced=false
: > rerun.log
for f in $(git ls-files --others --exclude-standard -- "$CORPUS"); do
  name=$(basename "$f")
  echo "\$ go test -run '^FuzzEditor\$/^$name\$' ./internal/editor" >> rerun.log
  if ! go test -run "^FuzzEditor\$/^$name\$" -count 1 -timeout 5m ./internal/editor >> rerun.log 2>&1; then
    reproduced=true
  fi
done
cat rerun.log
echo "reproduced=$reproduced" >> "$GITHUB_OUTPUT"
