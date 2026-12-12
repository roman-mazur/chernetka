package ci

// Ensure compliance of imported actions.
workflows: [wName=string]: jobs: [jName=string]: steps: [
	...{
		uses?: =~"actions/.+@v7"
	}
]
