package extgit

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// runGit runs git with the args in dir and returns its output.
func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// Reading must not take the index lock the user's git commands may need.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	return cmd.Output()
}

// gitDir returns the absolute path of the git directory of the repository
// that dir is in. ok is false if it's not in a repository or git is missing.
func gitDir(ctx context.Context, dir string) (path string, ok bool) {
	out, err := runGit(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", false
	}
	return string(bytes.TrimSpace(out)), true
}

// headLines returns the lines of the file at path as it's committed in HEAD,
// split the way the editor splits the files. ok is false if the file is not
// committed: it's untracked, only added to the index, or there are no commits.
func headLines(ctx context.Context, path string) (lines []string, ok bool) {
	// The ./ path is relative to the working directory of git, so the path in
	// the repository is not needed.
	out, err := runGit(ctx, filepath.Dir(path), "cat-file", "blob", "HEAD:./"+filepath.Base(path))
	if err != nil {
		return nil, false
	}
	lines = strings.Split(string(out), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines, true
}

// headState identifies the state of HEAD of a repository: the files git updates
// when HEAD moves, with a commit, a checkout or a reset, are expected to change
// their size or modification time.
type headState [3]struct {
	size, modTime int64
}

// readHeadState returns the current state of HEAD of the git directory.
func readHeadState(gitDir string) headState {
	var res headState
	for i, name := range []string{"HEAD", "index", filepath.Join("logs", "HEAD")} {
		if info, err := os.Stat(filepath.Join(gitDir, name)); err == nil {
			res[i].size, res[i].modTime = info.Size(), info.ModTime().UnixNano()
		}
	}
	return res
}
