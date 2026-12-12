@extern(embed)

package ci

import (
	"list"

	"cue.dev/x/githubactions"
)

workflows: test: githubactions.#Workflow & {
	name: "Test"
	on: {
		push: branches: ["main"]
		pull_request: branches: ["main"]
	}

	defaults: run: shell: "bash"

	jobs: "generate-check": {
		"runs-on": "ubuntu-latest"
		steps: list.Concat([#goSetup, [
			{
				name: "Check the generated workflows"
				run: """
					go generate ./internal/ci
					git diff --exit-code -- .github/workflows
					"""
			},
		]])
	}

	// The coverage is reported on every OS: some code is built for one of them only.
	// It's reported when the tests fail too, the profile is written anyway.
	for _, runType in ["ubuntu-latest", "windows-latest"] {
		jobs: "test-\(runType)": {
			"runs-on": runType
			steps: list.Concat([#goSetup, [
				{
					name: "Run tests"
					env: CHEMONKEY: "1"
					run: "go test -coverprofile=coverage.out ./..."
				},
				{
					name: "Report the coverage"
					if:   "!cancelled()"
					run:  _ @embed(file=coverage/report.sh, type=text)
				},
				{
					name: "Upload the coverage"
					if:   "!cancelled()"
					uses: "actions/upload-artifact@v4"
					with: {
						name:                "coverage-\(runType)"
						path:                "coverage.out\ncoverage.html"
						"if-no-files-found": "ignore"
					}
				},
			]])
		}
	}
}
