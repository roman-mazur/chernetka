#!/usr/bin/env bash
# Reports the coverage of the tests in coverage.out: writes coverage.html, and adds the coverage
# of every package to the job summary.

set -euo pipefail
if [ ! -f coverage.out ]; then
  echo "coverage.out is not written: the tests did not run" >&2
  exit 0
fi
go tool cover -html=coverage.out -o coverage.html

# A line of the profile is a block of a file: "path/file.go:line.column,line.column statements count".
# A package is tested once, so a block is listed once.
module=$(go list -m)
blocks() {
  awk 'NR > 1 { pkg = $1; sub(/\/[^\/]*$/, "", pkg); print pkg, $2, ($3 > 0 ? $2 : 0) }' coverage.out
}
percent='function percent(c, s) { return s ? sprintf("%.1f%%", 100 * c / s) : "-" }'

{
  echo "## Test coverage on $RUNNER_OS"
  echo
  blocks | awk "$percent"'{ s += $2; c += $3 } END { printf "Total: %s of %d statements\n", percent(c, s), s }'
  echo
  echo "<details><summary>Packages</summary>"
  echo
  echo "| Package | Statements | Covered |"
  echo "| --- | ---: | ---: |"
  blocks | awk -v module="$module/" "$percent"'
    { if (index($1, module) == 1) $1 = substr($1, length(module) + 1); s[$1] += $2; c[$1] += $3 }
    END { for (p in s) printf "| %s | %d | %s |\n", p, s[p], percent(c[p], s[p]) }' | sort
  echo
  echo "</details>"
} >> "$GITHUB_STEP_SUMMARY"
