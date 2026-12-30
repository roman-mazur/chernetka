#!/usr/bin/env bash
# Restores the fuzz cache of GOCACHE from the fuzz-corpus artifact of the latest run that saved it.
# The artifact is merged into the cache: the cache of setup-go can hold some of its inputs already,
# and gh run download doesn't overwrite files.

dir="$(go env GOCACHE)/fuzz"
echo "FUZZCACHE=$dir" >> "$GITHUB_ENV"
run=$(gh api "repos/$GITHUB_REPOSITORY/actions/artifacts?name=fuzz-corpus&per_page=1" \
  --jq '.artifacts[] | select(.expired | not) | .workflow_run.id')
if [ -z "$run" ]; then
  echo "no corpus of the previous runs, starting from the seeds"
  exit 0
fi
tmp="$(mktemp -d)"
gh run download "$run" --repo "$GITHUB_REPOSITORY" --name fuzz-corpus --dir "$tmp"
mkdir -p "$dir"
cp -R "$tmp/." "$dir/"
echo "restored $(find "$tmp" -type f | wc -l) inputs from run $run, $(find "$dir" -type f | wc -l) in the cache"
